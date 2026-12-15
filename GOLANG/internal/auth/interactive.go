package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"caravelamcp/internal/config"
)

// clientSecretsFile is the "installed" (native app) section of the
// client-secret JSON downloaded from the Google Cloud console. Only
// these fields are used.
type clientSecretsFile struct {
	Installed struct {
		ClientID     string   `json:"client_id"`
		ClientSecret string   `json:"client_secret"`
		AuthURI      string   `json:"auth_uri"`
		TokenURI     string   `json:"token_uri"`
		RedirectURIs []string `json:"redirect_uris"`
	} `json:"installed"`
}

func loadClientSecrets(path string) (*clientSecretsFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	var cs clientSecretsFile
	if err := json.Unmarshal(data, &cs); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	return &cs, nil
}

// RunInteractiveAuth performs the one-time OAuth consent flow for one
// account: it binds a loopback HTTP server on an OS-assigned port, prints
// the consent URL for the user to open, waits for Google to redirect an
// authorization code back, exchanges it, and writes the resulting token
// to config.TokensFileFor(account). The client secret is read from
// config.ClientSecretsFileFor(account).
//
// NOTE: this cannot run unattended — a human must approve consent in a
// browser. There is no scripted path; when an agent needs a token it
// must ask the user to run caravelamcp-authenticate.
func RunInteractiveAuth(ctx context.Context, account string) error {
	if account == "" {
		account = config.DefaultAccount()
	}
	secretsPath := config.ClientSecretsFileFor(account)
	tokensPath := config.TokensFileFor(account)

	cs, err := loadClientSecrets(secretsPath)
	if err != nil {
		return err
	}

	listener, err := newLocalListener()
	if err != nil {
		return fmt.Errorf("starting local redirect server: %w", err)
	}
	defer listener.Close()

	redirectURI := fmt.Sprintf("http://localhost:%d", listener.Port())

	oauthCfg := &oauth2.Config{
		ClientID:     cs.Installed.ClientID,
		ClientSecret: cs.Installed.ClientSecret,
		Endpoint:     google.Endpoint,
		RedirectURL:  redirectURI,
		Scopes:       config.Scopes,
	}

	state, err := randomState()
	if err != nil {
		return err
	}

	authURL := oauthCfg.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.ApprovalForce)
	fmt.Println("Open this URL in a browser to grant consent:")
	fmt.Println()
	fmt.Println(authURL)
	fmt.Println()
	fmt.Println("Waiting for the redirect back to", redirectURI, "...")

	code, err := listener.WaitForCode(ctx, state)
	if err != nil {
		return err
	}

	tok, err := oauthCfg.Exchange(ctx, code)
	if err != nil {
		return fmt.Errorf("exchanging auth code for token: %w", err)
	}

	st := &storedToken{
		Token:        tok.AccessToken,
		RefreshToken: tok.RefreshToken,
		TokenURI:     google.Endpoint.TokenURL,
		ClientID:     cs.Installed.ClientID,
		ClientSecret: cs.Installed.ClientSecret,
		Scopes:       config.Scopes,
		Expiry:       tok.Expiry.UTC().Format(time.RFC3339Nano),
		Account:      account,
	}
	if err := saveStoredToken(st, tokensPath); err != nil {
		return fmt.Errorf("saving %s: %w", tokensPath, err)
	}

	fmt.Printf("Saved credentials for account %q to %s\n", account, tokensPath)
	return nil
}

func randomState() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// localListener is a minimal single-shot HTTP server for the OAuth
// "installed app" loopback redirect: bound on 127.0.0.1 with an
// OS-assigned port, single request, then shut down.
type localListener struct {
	srv              *http.Server
	port             int
	codeCh           chan string
	errCh            chan error
	closeCh          chan struct{}
	setExpectedState func(string)
}

func newLocalListener() (*localListener, error) {
	mux := http.NewServeMux()
	ll := &localListener{
		codeCh:  make(chan string, 1),
		errCh:   make(chan error, 1),
		closeCh: make(chan struct{}),
	}

	var expectedState string
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if errParam := q.Get("error"); errParam != "" {
			ll.errCh <- fmt.Errorf("OAuth consent denied or failed: %s", errParam)
			fmt.Fprintln(w, "Consent denied — you can close this tab.")
			return
		}
		if expectedState != "" && q.Get("state") != expectedState {
			ll.errCh <- fmt.Errorf("OAuth state mismatch (possible CSRF)")
			http.Error(w, "state mismatch", http.StatusBadRequest)
			return
		}
		code := q.Get("code")
		if code == "" {
			http.Error(w, "missing code", http.StatusBadRequest)
			return
		}
		fmt.Fprintln(w, "Authentication complete — you can close this tab.")
		ll.codeCh <- code
	})

	srv := &http.Server{Handler: mux}
	// Port 0: the OS picks a free port; it goes into the redirect URI.
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	ll.srv = srv
	ll.port = ln.Addr().(*net.TCPAddr).Port

	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			ll.errCh <- err
		}
	}()

	ll.setExpectedState = func(s string) { expectedState = s }
	return ll, nil
}

func (l *localListener) Port() int { return l.port }

func (l *localListener) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return l.srv.Shutdown(ctx)
}

func (l *localListener) WaitForCode(ctx context.Context, state string) (string, error) {
	l.setExpectedState(state)
	select {
	case code := <-l.codeCh:
		return code, nil
	case err := <-l.errCh:
		return "", err
	case <-ctx.Done():
		return "", ctx.Err()
	case <-time.After(5 * time.Minute):
		return "", fmt.Errorf("timed out waiting for OAuth redirect")
	}
}
