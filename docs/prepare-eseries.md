# Prepare E-Series Storage Systems

E-Series-MCP connects to the SANtricity Web Services API embedded in each E-Series and EF-Series controller (`https://<controller>:8443/devmgr/v2`). Use a local or directory (LDAP) user's credentials, or a [SANtricity access token](#access-tokens).

## User Permission Requirements

The SANtricity role associated with the credentials determines which operations the server can perform:

| SANtricity role   | Built-in local user | What works                                                                                       |
|-------------------|---------------------|--------------------------------------------------------------------------------------------------|
| `storage.monitor` | `monitor`           | Read-only tools only. Run the server with `--read-only` so that mutating tools are not offered.  |
| `storage.admin`   | `storage`           | All tools: storage pools, volumes, hosts, host groups, volume mappings and snapshots.            |
| `root.admin`      | `admin`             | All tools. Prefer a `storage.admin` user so E-Series-MCP cannot change security settings.         |

1. In SANtricity System Manager, open **Settings > Access Management**.
2. On the **Local User Roles** tab, set a password for the `monitor` or `storage` user, or on the **Directory Services** tab map an LDAP group to the role you need.
3. If the array accepts username and password authentication, verify the credentials with a read-only request. Set `controller` to its management address and replace `storage` with the account you configured. `curl` prompts for the password.

   ```bash
   controller=192.0.2.11
   curl --fail --user storage "https://${controller}:8443/devmgr/v2/storage-systems"
   ```

   The response should list exactly one storage system. Use the controller's embedded API, not a Web Services Proxy; the server rejects a response that lists multiple systems. If the controller uses a private CA, trust that CA or add `--cacert /path/to/array-ca.pem` to the check.

## Configuration File

The E-Series-MCP server uses a configuration file to store storage system connection details.

!!! note "Storage system names in your eseries.yaml"

    The poller names you specify in the `eseries.yaml` file will be used as identifiers for those storage systems in the MCP API (the `system_name` tool argument), so choose them wisely.

The following `eseries.yaml` defines two storage systems. You can also use an existing Harvest config. The server applies `Defaults` first, then skips pollers without `addr` or without an E-Series collector (`Eseries`, `EseriesPerf`, or `EseriesMel`; names are case-sensitive).

```yaml
Defaults:
  collectors:
    - Eseries
    - EseriesPerf

Pollers:
  array1:
    addr: 192.0.2.11
    username: storage
    credentials_script:
      path: /path/to/credentials_script
      schedule: always
  array2:
    addr: 192.0.2.41
    username: monitor
    password: "<SANTRICITY_PASSWORD>"
```

Below is a table describing the configuration options:

| Option | Type | Description | Default |
|--------|------|-------------|---------|
| Poller name | required | Key under `Pollers`; used as `system_name` in tool calls. | — |
| `addr` | required, string | Controller management address (IPv4, IPv6, or FQDN). Append `:port` to override port `8443`; use `[IPv6]:port` for IPv6 with a port. | — |
| `collectors` | required, list | Include at least one E-Series collector. May be inherited from `Defaults`. | — |
| `username` | string | Username for Basic authentication or a default for a file or script. | — |
| `password` | string | Password for Basic authentication. For production, prefer a `credentials_script` or `credentials_file`. | — |
| `use_insecure_tls` | optional, boolean | Skip controller certificate verification. Use only for testing. A poller can override a `true` value in `Defaults` with `false`. | `false` |
| `credentials_file` | optional, string | Absolute path, or a path relative to the server's working directory. See [Credentials File](#credentials-file). | — |
| `credentials_script` | optional, section | Settings for an external [credentials script](#credentials-script). | — |

## Serving over HTTPS (TLS)

The MCP server uses HTTP by default. To serve Streamable HTTP over TLS, add a top-level `Tls` block (capital `T`) to `eseries.yaml` with a PEM-encoded certificate and its matching key:

```yaml
Tls:
  cert_file: /path/to/server-cert.pem
  key_file: /path/to/server-key.pem
```

With this block configured, the MCP endpoint and `/health` use HTTPS (TLS 1.3 or later). If you're running in a container, make both files available at the configured paths inside it.

| Option      | Type                | Description                                                                                                                                        | Default |
|-------------|---------------------|--------------------------------------------------------------------------------------------------------------------------------------------------|---------|
| `Tls`       | optional, section   | Top-level section that enables HTTPS for the MCP server's own transport. When present, both `cert_file` and `key_file` are required.             | -       |
| `cert_file` | required (in `Tls`) | Path to the PEM-encoded server certificate (or certificate chain) presented to MCP clients. Path may be absolute or relative to the working directory. | -       |
| `key_file`  | required (in `Tls`) | Path to the PEM-encoded private key matching `cert_file`. Path may be absolute or relative to the working directory.                            | -       |

!!! note "`Tls` vs. `use_insecure_tls`"

    The top-level `Tls` block controls TLS for connections **from MCP clients to the E-Series-MCP server**. It is independent of the per-poller `use_insecure_tls` option, which only affects the outbound connections **from E-Series-MCP to your E-Series storage systems**.

!!! warning "Both files are required"

    If you set the `Tls` block, you must provide **both** `cert_file` and `key_file`. Supplying only one (or leaving either blank) causes the server to fail at startup with a configuration error.


### Example: Creating a Local Test Certificate

For local testing, use [mkcert](https://github.com/FiloSottile/mkcert) to create a certificate signed by a locally trusted CA. The server does not generate certificates.

```bash
mkcert -install
mkcert -cert-file localhost.pem -key-file localhost-key.pem localhost 127.0.0.1 ::1
```

Set `Tls.cert_file` and `Tls.key_file` to `localhost.pem` and `localhost-key.pem`.

### Connect an MCP Client Using the Test Certificate

If the MCP server is listening on port `8083` as in [Installation](install.md), check its HTTPS listener:

```bash
curl --fail --cacert "$(mkcert -CAROOT)/rootCA.pem" https://localhost:8083/health
```

For VS Code, change the MCP server URL to `https://localhost:8083/`. If VS Code is not already running and needs the local CA to trust the server, launch it with:

```bash
NODE_EXTRA_CA_CERTS="$(mkcert -CAROOT)/rootCA.pem" code .
```

## Authentication

These settings authenticate outbound requests to SANtricity. To authenticate inbound requests from MCP clients, see [MCP OAuth](mcp-oauth.md).

The server uses the first configured source in this order. If a configured source fails, it does not fall back to the next one.

1. **Credentials Script** (`credentials_script.path`)
2. **Credentials File** (`credentials_file`)
3. **Static Credentials** (`username` and `password`)

### Static Credentials

Set `username` and `password` on the poller for Basic authentication. Avoid keeping passwords in `eseries.yaml` for production use.

### Credentials File

`credentials_file` keeps the credentials in a separate YAML file. The server reads the credentials for the matching `Pollers` key. If the file omits `username`, the server uses the one in `eseries.yaml`.

Snippet from `eseries.yaml`:

```yaml
Pollers:
  array1:
    addr: 192.0.2.11
    collectors: [Eseries]
    credentials_file: secrets/array1.yml
```

Example `secrets/array1.yml`:

```yaml
Pollers:
  array1:
    username: storage
    password: "<SANTRICITY_PASSWORD>"
```

Set restrictive permissions on the credentials file, for example `chmod 600 secrets/array1.yml`. Relative paths are resolved from the server's working directory, not from the location of `eseries.yaml`.

### Credentials Script

The `credentials_script` feature allows you to fetch authentication credentials dynamically via an external script.
This can be configured in the `Pollers` section of your `eseries.yaml` file, as shown in the example below.

The server invokes `credentials_script.path` with the arguments `addr` and, if configured, `username`. The first argument is passed as written in the config, including any port.

- The first argument `$addr` is the address of the storage system taken from the `addr` field under the `Pollers` section of your `eseries.yaml` file.
- The second argument `$username` is the username for the storage system taken from the `username` field under the `Pollers` section of your `eseries.yaml` file.
  If your `eseries.yaml` does not include a username, nothing will be passed.

The script should return the credentials to E-Series-MCP by writing the response to the script's standard output (stdout) as YAML.

#### Script Output

For Basic authentication, write a YAML object with `password` and, optionally, `username`. If `username` is not returned, the server uses the poller's `username`. Quote values with special meaning in YAML.

```yaml
username: storage
password: "<SANTRICITY_PASSWORD>"
```

To send `Authorization: Bearer <token>` to the SANtricity controller, return a SANtricity access token as `authToken`. This takes precedence over `username` and `password` in the script output.

```yaml
authToken: "<SANTRICITY_ACCESS_TOKEN>"
```

| Option | Type | Description | Default |
|--------|------|-------------|---------|
| `path` | required, string | Absolute path or a path relative to the server's working directory. Use `./` for a script in that directory. | — |
| `schedule` | Go duration or `always` | A positive duration caches the output in memory per poller. `always` runs the script for every request; an invalid duration falls back to `24h`. | `always` |
| `timeout` | Go duration | Time limit for the script; the server cancels the command when the limit expires. | `10s` |

#### Example

```yaml
Pollers:
  array1:
    addr: 192.0.2.11
    collectors: [Eseries]
    username: storage
    credentials_script:
      path: ./get_credentials
      schedule: 3h
      timeout: 10s
```

Place the executable `get_credentials` script in the server's working directory. For example, it could print credentials YAML stored in a file mounted outside the source checkout:

```bash
#!/busybox/sh
exec /busybox/busybox cat /secure/array1-credentials.yaml
```

This example uses the container's BusyBox shell. For a native install, use `#!/bin/sh` and `exec cat /secure/array1-credentials.yaml`.

### Access Tokens

SANtricity OS 11.74 and later can authenticate REST API requests with an access token instead of a username and password. An access token belongs to a local or directory (LDAP) user, has that user's permissions, and expires after a set duration. On storage systems with SAML enabled, the REST API does not accept usernames and passwords, so an access token is the only way E-Series-MCP can log in.

E-Series-MCP uses access tokens through a [credentials script](#credentials-script) that prints `authToken: <token>`. The server sends it to the controller as `Authorization: Bearer <token>`. With a positive cache duration, script output is cached in memory and concurrent requests share one refresh per poller. A `401` invalidates the cached credentials used by that request, so the next request can ask the script for new credentials. The failed request is never replayed automatically. E-Series-MCP does not create, persist, or revoke access tokens itself.

To use access tokens:

1. Check in System Manager whether access tokens are enabled. If Basic authentication is available, this read-only request also returns a `maxDuration` greater than 0 when they are enabled:

    ```bash
    controller=192.0.2.11
    curl --fail --user monitor "https://${controller}:8443/devmgr/v2/access-token/settings"
    ```

2. If `maxDuration` is 0, an administrator enables access tokens in SANtricity System Manager: **Settings > Access Management > Access Tokens > View/Edit Access Token Settings**, and selects **Enable access tokens**.
3. Log in to System Manager as the user E-Series-MCP should act as, select **Create Access Token**, choose how long it is valid, and copy or download the token. System Manager shows it only once.
4. Make the token available to the credentials script, e.g. in a file only the E-Series-MCP user can read, and set `schedule` shorter than the time until you replace the token, so a replaced token is picked up.

A script can also create a token itself with `POST /devmgr/v2/access-token` and a body of `{"duration": <seconds>}`. That request must authenticate with a username and password; a request authenticated with an access token cannot create another one. The storage system may shorten the duration to its `maxDuration`. Set `schedule` shorter than the effective duration. This example requires Bash, `curl`, and `jq`; run it where those tools and the controller's trusted CA are available.

```bash
#!/bin/bash
set -euo pipefail
# This example expects an IPv4 address or hostname in addr, with no port.
token=$(curl --fail --silent --show-error --user "$2:$(cat /secure/array1.password)" \
  --header 'Content-Type: application/json' \
  --data '{"duration": 3600}' "https://$1:8443/devmgr/v2/access-token" |
  jq -er '.accessToken | strings | select(length > 0)')
printf 'authToken: %s\n' "$token"
```

```yaml
Pollers:
  array1:
    addr: 192.0.2.11
    collectors: [Eseries]
    username: storage
    credentials_script:
      path: ./create_token
      schedule: 50m
```

Limitations:

- Access tokens require SANtricity OS 11.74 or later. Older storage systems accept only usernames and passwords.
- The embedded Web Services API accepts SANtricity access tokens, not tokens from an external OAuth or OpenID Connect provider.
- A token cannot be refreshed. When it expires, requests fail with HTTP 401 until the script returns a new token, so keep `schedule` shorter than the token's lifetime.
- Turning off **Enable access tokens** stops all tokens from working, and **Revoke All Access Tokens** invalidates every token on the storage system. Individual tokens cannot be revoked.

The automated contract tests cover Basic and Bearer headers, concurrent script refresh, and the next request after a 401 against mock controllers. They do not establish which firmware or array configurations are supported on hardware.

### Troubleshooting Credential Scripts

- Ensure that the account running E-Series-MCP can read and execute the script and read any files it needs.
- In a container, mount the script and its dependencies, and use paths inside the container in `eseries.yaml`. The [Distroless](https://github.com/GoogleContainerTools/distroless) debug image includes `#!/busybox/sh`; it does not include Bash, `curl`, or `jq`.
- Keep stdout reserved for credentials YAML. Check the script's output format with placeholder credentials; E-Series-MCP does not include script stdout or stderr in errors.