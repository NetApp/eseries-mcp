// © 2026 NetApp Inc., and its contributors

package server

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// validName matches SANtricity user labels: letters, digits, underscore, hyphen and pound sign,
// at most 30 characters.
var validName = regexp.MustCompile(`^[A-Za-z0-9_#-]{1,30}$`)

func validateName(name string) error {
	if !validName.MatchString(name) {
		return fmt.Errorf("%s contains an invalid character or is too long; names may only contain A-Z, a-z, 0-9, _, - and #, and be at most 30 characters long", name)
	}
	return nil
}

// requireName checks that a required name is set and valid. kind is used in the error message.
func requireName(kind, name string) error {
	if name == "" {
		return fmt.Errorf("%s name is required", kind)
	}
	return validateName(name)
}

// validateMappingTarget checks that exactly one of host and hostGroup is set.
func validateMappingTarget(host, hostGroup string) error {
	if host == "" && hostGroup == "" {
		return errors.New("one of host_name or host_group_name is required")
	}
	if host != "" && hostGroup != "" {
		return errors.New("only one of host_name or host_group_name may be set")
	}
	return nil
}

func lockBusy(system string) error {
	return fmt.Errorf("another write operation is in progress on storage system %s, please try again", system)
}

func unsupportedOperation(op string) error {
	return fmt.Errorf("unsupported operation %q; supported values: update, delete", strings.TrimSpace(op))
}
