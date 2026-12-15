# CaravelaMCP

Suíte de servidores MCP em Go para ferramentas de SEO/marketing do Google
(+ Bing Webmaster Tools). Um binário estático, sem venv, sem resolução de
dependência em runtime.

O código, a documentação e o setup vivem em **[`GOLANG/`](GOLANG/)** —
comece por [`GOLANG/README.md`](GOLANG/README.md).

## Estado

- **`GOLANG/`** — a implementação atual. Uma família de binários que
  compartilham `internal/` e credenciais OAuth (uma por conta Google;
  o `caravelamcp` aceita um argumento `account` opcional nas tools):
  - `caravelamcp` — 59 tools, 15 serviços de SEO/analytics (só leitura).
  - `mailmcp` — 31 tools, Gmail completo.
  - `drivemcp` — 26 tools, Google Drive completo (leitura e escrita).
  - `mapsmcp` — 4 tools, Google Maps Platform (API key, sem OAuth).
  - `caravelamcp-authenticate` — fluxo de consentimento OAuth (uma vez).
  - `caravelamcp-smoketest` — health check read-only contra as APIs reais.

  Instalável via `sudo make install PREFIX=/usr`. Config em
  `~/.config/caravelamcp/` (ver `GOLANG/README.md` § Configuration e
  `caravelamcp.conf(5)`).
- **`src/google_marketing_mcp/`** — a implementação Python **original,
  aposentada em 2026-09-05**. Mantida no histórico do git apenas para
  referência; não é mais registrada em nenhum cliente MCP e não recebe
  manutenção. Foi substituída 1:1 pelo port Go.

## Planejamento em curso

O split do `caravelamcp` numa família de binários menores está em
andamento: `mailmcp`, `drivemcp` e `mapsmcp` já saíram; `calmcp`
(Calendar) e `gcpmcp` (Cloud Support, só leitura) estão previstos.
