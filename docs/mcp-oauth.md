# MCP OAuth

Use `McpAuth` in `eseries.yaml` to require an OAuth bearer token on inbound MCP requests. This is separate from the [credentials](prepare-eseries.md#authentication) E-Series-MCP sends to the SANtricity Web Services API.

## Prerequisites

- An OpenID Connect (OIDC) issuer reachable from the MCP server. The server fetches the issuer's discovery document and JSON Web Key Set (JWKS) at startup.
- A signed JWT access token issued for the configured audience. Use the same token issuer and, if configured, scope when obtaining the token for your client.
- HTTPS for clients connecting over the network. See [Serving over HTTPS](prepare-eseries.md#serving-over-https-tls).

## Configuration File

Add this top-level section to your [configuration file](install.md#configuration-file), alongside `Pollers`. Replace the example issuer and audience with values from your identity provider. `audience` is the expected `aud` claim and need not be the URL clients connect to.

```yaml
McpAuth:
  issuer: https://idp.example.com/realms/storage
  audience: https://mcp.example.com
```

| Option | Type | Description |
|--------|------|-------------|
| `issuer` | required, string | Issuer URL. The server reads `jwks_uri` from the issuer's `/.well-known/openid-configuration` document. |
| `audience` | required, string | Expected audience in the token's `aud` claim. |
| `alg` | optional, string or list | Override the algorithms derived from the issuer's JWKS. Accepts `alg: RS256` or `alg: [RS256, ES256]`. |
| `scope` | optional, string | One required scope in the token's space-separated `scope` claim. If omitted, no scope is required. |

The server supports RSA (`RS256`, `RS384`, `RS512`), RSA-PSS (`PS256`, `PS384`, `PS512`), ECDSA (`ES256`, `ES384`, `ES512`), and Ed25519 (`EdDSA`). When `alg` is omitted, the server uses each key's advertised algorithm or infers it from the key type and curve. An RSA key without an advertised algorithm defaults to `RS256`.

!!! note "OAuth is optional"

    Without `McpAuth`, the server does not require client authentication.

## MCP Client Integration

The client sends `Authorization: Bearer <MCP_ACCESS_TOKEN>` to the MCP endpoint. For example, in VS Code, use `.vscode/mcp.json` with a secret input:

```json
{
  "servers": {
    "eseries-mcp": {
      "type": "http",
      "url": "https://mcp.example.com/",
      "headers": {
        "Authorization": "Bearer ${input:mcp-access-token}"
      }
    }
  },
  "inputs": [
    {
      "id": "mcp-access-token",
      "type": "promptString",
      "description": "MCP OAuth access token",
      "password": true
    }
  ]
}
```

Do not substitute a SANtricity access token here. Both connections can use `Authorization: Bearer`, but the MCP token comes from your OIDC issuer and the SANtricity token goes from the server to the storage controller.

## Protected Resource Metadata

When `McpAuth` is configured, `/.well-known/oauth-protected-resource` returns the resource identifier, authorization server, and any required scope. The server checks token signature, issuer, audience, expiration, and configured scope. Unauthorized MCP requests receive a `401` challenge with `WWW-Authenticate`. The MCP server validates access tokens; the identity provider issues them. `/health` does not require a bearer token.
