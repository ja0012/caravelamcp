"""Run once, interactively, to grant OAuth consent for all scopes:

    python -m google_marketing_mcp.authenticate
"""

from .auth import run_interactive_auth

if __name__ == "__main__":
    run_interactive_auth()
