#!/bin/bash
# © 2026 NetApp Inc., and its contributors

# Example credentials script for eseries-mcp
# This script receives the storage system address as $1 and optionally the username as $2
# It must output YAML to stdout with a password or an authToken, and optionally a username

# Arguments:
SYSTEM_ADDR="$1"
USERNAME="$2"

# Example 1: Return password only (username will be taken from config)
# echo "password: MySecretPassword"

# Example 2: Return both username and password
# echo "username: admin"
# echo "password: MySecretPassword"

# Example 3: Return a SANtricity access token (SANtricity OS 11.74 and later), sent as a bearer token
# echo "authToken: $(cat /secure/${SYSTEM_ADDR}.token)"

# Example 4: Fetch from environment variables
# echo "password: ${ESERIES_PASSWORD}"

# Example 5: Fetch from a secrets manager (e.g., AWS Secrets Manager, HashiCorp Vault, etc.)
# This example assumes you have a secrets manager CLI installed
# SECRET=$(secrets-manager get "eseries/${SYSTEM_ADDR}")
# echo "password: ${SECRET}"

# Example 6: Generate a temporary password from an external auth system
# TEMP_PASS=$(curl -s "https://auth.example.com/get-temp-password?host=${SYSTEM_ADDR}&user=${USERNAME}")
# echo "password: ${TEMP_PASS}"

# For this example, we'll just return a hardcoded password
# In production, fetch from a secure location!
echo "password: your-secure-password-here"
