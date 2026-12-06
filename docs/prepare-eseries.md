## Prepare E-Series storage systems for E-Series-MCP

E-Series-MCP connects to the SANtricity Web Services API that is embedded in each E-Series and EF-Series controller (`https://<controller>:8443/devmgr/v2`). It requires login credentials for a local or directory (LDAP) user of the storage system.

## User Permission Requirements for the E-Series Storage System

SANtricity uses role-based access control. The role of the user E-Series-MCP logs in with decides which tools work:

| SANtricity role   | Built-in local user | What works                                                                                       |
|-------------------|---------------------|--------------------------------------------------------------------------------------------------|
| `storage.monitor` | `monitor`           | Read-only tools only. Run the server with `--read-only` so that mutating tools are not offered.  |
| `storage.admin`   | `storage`           | All tools: storage pools, volumes, hosts, host groups, volume mappings and snapshots.            |
| `root.admin`      | `admin`             | All tools. Prefer a `storage.admin` user so E-Series-MCP cannot change security settings.         |

1. In SANtricity System Manager, open **Settings > Access Management**.
2. On the **Local User Roles** tab, set a password for the `monitor` or `storage` user, or on the **Directory Services** tab map an LDAP group to the role you need.
3. Verify the credentials with a read-only request:

```bash
curl -k -u storage:<password> https://<controller>:8443/devmgr/v2/storage-systems
```

The response lists exactly one storage system. If it lists several, `addr` points at a Web Services Proxy instead of a controller; E-Series-MCP needs the controller's embedded API.

## eseries.yaml configuration

The E-Series-MCP server uses a configuration file to store storage system connection details.

!!! note "Storage system names in your eseries.yaml"

    The poller names you specify in the `eseries.yaml` file will be used as identifiers for those storage systems in the MCP API (the `system_name` tool argument), so choose them wisely.

Below is an example `eseries.yaml` configuration file for two storage systems, `ef600` and `e4000`.
If you use Harvest, this file shares the same format as the `harvest.yml`, so you can use your `harvest.yml` with E-Series-MCP.
Only pollers with an E-Series collector (`Eseries`, `EseriesPerf` or `EseriesMel`) are used; pollers without one, including pollers with no collectors, are skipped.

```yaml
Defaults:
  collectors:
    - Eseries
    - EseriesPerf

Pollers:
  ef600:
    addr: 192.0.2.11
    use_insecure_tls: true
    username: storage
    credentials_script:
      path: /path/to/credentials_script
      schedule: always
  e4000:
    addr: 192.0.2.41
    use_insecure_tls: true
    username: storage
    password: password
```

Below is a table describing the configuration options:

| Option               | Type              | Description                                                                                                                                                                                                     | Default |
|----------------------|-------------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|---------|
| poller-name          | required          | The name of the storage system. Used as `system_name` in tool calls.                                                                                                                                                                | -       |
| `addr`               | required          | The IPv4, IPv6 or FQDN of one of the storage system's controllers, with an optional port. Port 8443 is used when no port is given.                                                                                                                                                                    | -       |
| `username`           |                   | The username for authentication.                                                                                                                                                                                | -       |
| `password`           |                   | The password for authentication. Not recommended for production use. Use `credentials_script` or `credentials_file` instead. See [authentication](#authentication) for details                                  | -       |
| `use_insecure_tls`   | optional, bool    | Set to `true` to allow insecure TLS connections (e.g., self-signed certificates). Not recommended for production use. When set in the `Defaults` section, an individual poller may override it back to `false`. | false   |
| `credentials_file`   | optional, string  | Path to a yaml file that contains storage system credentials. The file should have the same shape as eseries.yaml. Path can be relative to eseries.yaml or absolute.                                                       |         |
| `credentials_script` | optional, section | Section that defines how E-Series-MCP should fetch credentials via external script. See [here](#credentials-script) for details. 	                                                                                 |         |
 
# Serving over HTTPS (TLS)

By default, the E-Series-MCP server exposes its streamable-HTTP transport over plain `http://`. To serve over `https://` instead, add a top-level `Tls` block (capital “T”, consistent with `Pollers` and `Defaults`) to your `eseries.yaml` that points to a PEM-encoded certificate and its matching private key:

```yaml
Tls:
  cert_file: /path/to/server-cert.pem
  key_file: /path/to/server-key.pem

Pollers:
  sar:
    addr: 192.0.2.11
    use_insecure_tls: true
    username: admin
    password: password
```

When the `Tls` block is present, the server starts with TLS enabled and advertises its endpoint as `https://<host>:<port>`. When it is omitted, the server serves over `http://`.

| Option      | Type                | Description                                                                                                                                        | Default |
|-------------|---------------------|--------------------------------------------------------------------------------------------------------------------------------------------------|---------|
| `Tls`       | optional, section   | Top-level section that enables HTTPS for the MCP server's own transport. When present, both `cert_file` and `key_file` are required.             | -       |
| `cert_file` | required (in `Tls`) | Path to the PEM-encoded server certificate (or certificate chain) presented to MCP clients. Path may be absolute or relative to the working directory. | -       |
| `key_file`  | required (in `Tls`) | Path to the PEM-encoded private key matching `cert_file`. Path may be absolute or relative to the working directory.                            | -       |

!!! note "`Tls` vs. `use_insecure_tls`"

    The top-level `Tls` block controls TLS for connections **from MCP clients to the E-Series-MCP server**. It is independent of the per-poller `use_insecure_tls` option, which only affects the outbound connections **from E-Series-MCP to your E-Series storage systems**.

!!! warning "Both files are required"

    If you set the `Tls` block, you must provide **both** `cert_file` and `key_file`. Supplying only one (or leaving either blank) causes the server to fail at startup with a configuration error.


# Example: Creating a Self-Signed Certificate

For testing purposes, here's how to create a self-signed certificate (E-Series-MCP does not currently generate certificates for you):

1. Generate a Self-Signed Certificate by mkcert. More details about mkcert are available [here](https://github.com/FiloSottile/mkcert).
```
   # Setup the local CA
   mkcert -install
   # Generate trusted certificates for localhost
   mkcert localhost 127.0.0.1 ::1

   Created a new certificate valid for the following names:
   - "localhost"
   - "127.0.0.1"
   - "::1"
```
This will output pre-trusted localhost.pem and localhost-key.pem files in your current folder.

# Connect an MCP Client with a Self-Signed Certificate

You can validate the running MCP server with a trusted certificate using curl:

```
    curl --cacert localhost.pem https://localhost:8080
```

You can connect your VS Code MCP client to the running MCP server by passing the root CA certificate via the `NODE_EXTRA_CA_CERTS` environment variable.

```
    NODE_EXTRA_CA_CERTS="$(mkcert -CAROOT)/rootCA.pem" code .
```


# Authentication

The E-Series-MCP server supports multiple methods for managing authentication credentials with a priority-based system. 
This allows you to choose the best approach for your security requirements.

## Authentication Priority Order

When multiple authentication methods are configured for a storage system, the E-Series-MCP server will resolve them in the following priority order:

1. **Credentials Script**: If a credentials script is defined, the server will execute the script to retrieve credentials.
2. **Credentials File**: If a credentials file is specified, the server will read credentials from the file.
3. **Static Credentials**: Otherwise, the `username` and `password` defined directly in the `eseries.yaml` file are used.

If no authentication method is configured, the server will not be able to connect to the storage system and will log an error.
 
## Static Credentials 

Store the `username` and `password` directly in the `eseries.yaml` file. 
Storing the password in your `eseries.yaml` is not recommended for production use due to security risks.

## Credentials File

The `credentials_file` feature allows you to store credentials in a separate YAML file, keeping sensitive information out of your main configuration.

At runtime, the `credentials_file` will be read and the included credentials will be used to authenticate with the matching storage system(s).

The format of the `credentials_file` is similar to `eseries.yaml` and can contain credentials for multiple storage systems. 

Example:

Snippet from `eseries.yaml`:

```yaml
Pollers:
  array1:
    addr: sar
    credentials_file: secrets/array1.yml
```

Example `secrets/array1.yml`:

```yaml
Pollers:
  array1:
    username: admin
    password: admin-password
```

Set restrictive permissions on the credentials file (e.g., `chmod 600 secrets/array1.yml`)

## Credentials Script

The `credentials_script` feature allows you to fetch authentication credentials dynamically via an external script.
This can be configured in the `Pollers` section of your `eseries.yaml` file, as shown in the example below.

At runtime, E-Series-MCP will invoke the script specified in the `credentials_script` `path` section. 
E-Series-MCP will call the script with one or two arguments depending on how your poller is configured
in the `eseries.yaml` file. The script will be called like this: `./script $addr` or `./script $addr $username`.

- The first argument `$addr` is the address of the storage system taken from the `addr` field under the `Pollers` section of your `eseries.yaml` file.
- The second argument `$username` is the username for the storage system taken from the `username` field under the `Pollers` section of your `eseries.yaml` file.
  If your `eseries.yaml` does not include a username, nothing will be passed.

The script should return the credentials to E-Series-MCP by writing the response to the script's standard output (stdout) as YAML.

### YAML format

If the script outputs a YAML object with `username` and `password` keys, E-Series-MCP will use both the `username` and `password` from the output. 
For example, if the script writes the following, E-Series-MCP will use `myuser` and `mypassword` for the storage system's credentials.

   ```yaml
   username: myuser
   password: mypassword
   ```
If only the `password` is provided, E-Series-MCP will use the `username` from the `eseries.yaml` file, if available. 
If your username or password contains spaces, `#`, or other characters with special meaning in YAML, make sure you quote the value like so:
`password: "my password with spaces"`

If the script outputs a YAML object containing an `authToken`, E-Series-MCP will use this `authToken` when communicating with the storage system.
E-Series-MCP will include the `authToken` in the HTTP request's authorization header using the Bearer authentication scheme.
On E-Series, the `authToken` is a SANtricity access token; see [Access tokens](#access-tokens).

   ```yaml
   authToken: eyJhbGciOiJSUzI1NiIsInR5cCIgOiAiSldUIiwia2lkIiA6ICJEcEVkRmgyODlaTXpYR25OekFvaWhTZ0FaUnBtVlVZSDJ3R3dXb0VIWVE0In0.eyJleHAiOjE3MjE4Mj
   ```
When using `authToken`, the `username` and `password` fields are ignored if they are present in the script's output.

If the script doesn't finish within the specified `timeout`, E-Series-MCP will terminate the script and any spawned processes.

Credential scripts are defined under the `credentials_script` section within `Pollers` in your `eseries.yaml`.
Below are the options for the `credentials_script` section:

| parameter | type                    | description                                                                                                                                                                  | default |
|-----------|-------------------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|---------|
| path      | string                  | Absolute path to the script that takes two arguments: `addr` and `username`, in that order.                                                                                  |         |
| schedule  | go duration or `always` | Schedule for calling the authentication script. If set to `always`, the script is called for every request to the storage system; otherwise, the script's previous output is reused until the schedule elapses. The output is kept in memory per storage system and never written to disk. | 24h     |
| timeout   | go duration             | Maximum time E-Series-MCP will wait for the script to finish before terminating it and its descendants.                                                                         | 10s     |

### Example

Here is an example of how to configure the `credentials_script` in the `eseries.yaml` file:

```yaml
Pollers:
  array1:
    addr: 10.1.1.1
    username: admin # Optional: if not provided, the script must return the username
    credentials_script:
      path: ./get_credentials
      schedule: 3h
      timeout: 10s
```

In this example, the `get_credentials` script should be located in the same directory as the `eseries.yaml` file and should be executable.
It should output the credentials in a YAML format. Here are two example scripts:

`get_credentials` that outputs username and password in YAML format:
```bash
#!/bin/bash
cat << EOF
username: myuser
password: mypassword
EOF
```

`get_credentials` that outputs authToken in YAML format:
```bash
#!/bin/bash
# The access token was created in SANtricity System Manager and saved to a file only
# the user that runs E-Series-MCP can read.
cat << EOF
authToken: $(cat /secure/array1.token)
EOF
```

## Access tokens

SANtricity OS 11.74 and later can authenticate REST API requests with an access token instead of a username and password. An access token belongs to a local or directory (LDAP) user, has that user's permissions, and expires after a set duration. On storage systems with SAML enabled, the REST API does not accept usernames and passwords, so an access token is the only way E-Series-MCP can log in.

E-Series-MCP uses access tokens through a [credentials script](#credentials-script) that prints `authToken: <token>`. E-Series-MCP sends it as `Authorization: Bearer <token>`, keeps it in memory, and shares one in-flight refresh per poller when a configured cache duration elapses. A 401 invalidates the credentials used for that request, so the next request can ask the script for new credentials. The failed request is never replayed automatically. E-Series-MCP never creates, persists, or revokes access tokens itself.

To use access tokens:

1. Check that the storage system accepts access tokens. This read-only request returns a `maxDuration` greater than 0 when they are enabled:

    ```bash
    curl -k -u monitor:<password> https://<controller>:8443/devmgr/v2/access-token/settings
    ```

2. If `maxDuration` is 0, an administrator enables access tokens in SANtricity System Manager: **Settings > Access Management > Access Tokens > View/Edit Access Token Settings**, and selects **Enable access tokens**.
3. Log in to System Manager as the user E-Series-MCP should act as, select **Create Access Token**, choose how long it is valid, and copy or download the token. System Manager shows it only once.
4. Make the token available to the credentials script, e.g. in a file only the E-Series-MCP user can read, and set `schedule` shorter than the time until you replace the token, so a replaced token is picked up.

A script can also create a token itself with `POST /devmgr/v2/access-token` and a body of `{"duration": <seconds>}`. That request must authenticate with a username and password; a request authenticated with an access token cannot create another one. The storage system may shorten the duration to its `maxDuration`. Set `schedule` shorter than the duration:

```bash
#!/bin/bash
# $1 is addr (without a port) and $2 is username. Creates a token that is valid for one hour.
token=$(curl -sk -u "$2:$(cat /secure/array1.password)" -H 'Content-Type: application/json' \
  -d '{"duration": 3600}' "https://$1:8443/devmgr/v2/access-token" | jq -r .accessToken)
echo "authToken: $token"
```

```yaml
Pollers:
  array1:
    addr: 192.0.2.11
    username: storage
    credentials_script:
      path: ./create_token
      schedule: 50m
```

Limitations:

* Access tokens require SANtricity OS 11.74 or later. Older storage systems accept only usernames and passwords.
* The embedded Web Services API has no OAuth 2.0 or OpenID Connect token endpoint, so tokens from an external identity provider are not accepted; only SANtricity access tokens are.
* A token cannot be refreshed. When it expires, requests fail with HTTP 401 until the script returns a new token, so keep `schedule` shorter than the token's lifetime.
* Turning off **Enable access tokens** stops all tokens from working, and **Revoke All Access Tokens** invalidates every token on the storage system. Individual tokens cannot be revoked.

The automated contract tests cover Basic and Bearer headers, concurrent script refresh, and the next request after a 401 against mock controllers. They do not establish which firmware or array configurations are supported on hardware.

### Troubleshooting

* Make sure your script is executable
* When running E-Series-MCP from a container, ensure that you have mounted the credential script so that it is available inside the container and that you have updated the path in the `eseries.yaml` file to reflect the path inside the container.
* If running E-Series-MCP from a container, ensure that your [shebang](https://en.wikipedia.org/wiki/Shebang_(Unix)) references an interpreter that exists inside the container. E-Series-MCP containers are built from [Distroless](https://github.com/GoogleContainerTools/distroless) images, so you may need to use `#!/busybox/sh`.
* Ensure the user/group that executes your poller also has read and execute permissions on the script.
  One way to test this is to `su` to the user/group that runs E-Series-MCP
  and ensure that the `su`-ed user/group can execute the script too.
* Make sure that your script emits valid YAML. You can use [YAML Lint](http://www.yamllint.com/) to check your output. Test script output with `./script.sh 10.1.1.1 admin | yamllint -` to ensure the output is valid YAML.
* The server does not include script stdout or stderr in errors. Keep stdout reserved for credentials YAML; troubleshoot a failing script separately without printing its credentials.