package rest

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/netapp/eseries-mcp/eseries"
)

func (c *Client) getHost(ctx context.Context, name string) (eseries.Host, error) {
	return lookup(ctx, c, "/hosts", func(h eseries.Host) string { return h.Label }, "host", name)
}

func (c *Client) getHostGroup(ctx context.Context, name string) (eseries.HostGroup, error) {
	return lookup(ctx, c, "/host-groups", func(g eseries.HostGroup) string { return g.Label }, "host group", name)
}

// ResolveHostType returns the index of a host type given as its index, code (e.g. LnxALUA,
// VmwTPGSALUA) or name (e.g. "VMware ESXi"), matched case-insensitively.
func (c *Client) ResolveHostType(ctx context.Context, hostType string) (int, error) {
	var types []eseries.HostType
	if err := c.getJSON(ctx, "/host-types", &types); err != nil {
		return 0, err
	}
	want := strings.TrimSpace(hostType)
	index, indexErr := strconv.Atoi(want)
	codes := make([]string, 0, len(types))
	for _, t := range types {
		if (indexErr == nil && t.Index == index) || strings.EqualFold(t.Code, want) || strings.EqualFold(t.Name, want) {
			return t.Index, nil
		}
		codes = append(codes, t.Code)
	}
	return 0, fmt.Errorf("host type %q not found; supported host type codes: %s", hostType, strings.Join(codes, ", "))
}

func (c *Client) CreateHost(ctx context.Context, host eseries.HostCreate, hostGroupName string) error {
	if hostGroupName != "" {
		group, err := c.getHostGroup(ctx, hostGroupName)
		if err != nil {
			return err
		}
		host.GroupID = group.ID
	}
	return c.send(ctx, http.MethodPost, "/hosts", nil, host, nil)
}

// UpdateHost renames a host, changes its host type, or moves it into hostGroupName. When
// removeFromHostGroup is set the host leaves its host group.
func (c *Client) UpdateHost(ctx context.Context, name string, update eseries.HostUpdate, hostGroupName string, removeFromHostGroup bool) error {
	host, err := c.getHost(ctx, name)
	if err != nil {
		return err
	}
	switch {
	case removeFromHostGroup:
		update.GroupID = eseries.NullRef
	case hostGroupName != "":
		group, err := c.getHostGroup(ctx, hostGroupName)
		if err != nil {
			return err
		}
		update.GroupID = group.ID
	}
	return c.send(ctx, http.MethodPost, "/hosts/"+url.PathEscape(host.ID), nil, update, nil)
}

func (c *Client) AddHostPorts(ctx context.Context, hostName string, ports []eseries.HostPortCreate) error {
	host, err := c.getHost(ctx, hostName)
	if err != nil {
		return err
	}
	eseries.DefaultPortLabels(hostName, ports, len(host.HostSidePorts)+1)
	return c.send(ctx, http.MethodPost, "/hosts/"+url.PathEscape(host.ID), nil, eseries.HostUpdate{Ports: ports}, nil)
}

// RemoveHostPorts removes the host ports whose identifiers (IQN, WWPN or NQN) are listed.
func (c *Client) RemoveHostPorts(ctx context.Context, hostName string, portIDs []string) error {
	host, err := c.getHost(ctx, hostName)
	if err != nil {
		return err
	}
	refs := make([]string, 0, len(portIDs))
	for _, want := range portIDs {
		ref := ""
		for _, p := range host.HostSidePorts {
			if eseries.NormalizePortID(p.Address) == eseries.NormalizePortID(want) {
				ref = p.ID
				break
			}
		}
		if ref == "" {
			return fmt.Errorf("failed to get host port=%s on host=%s because it does not exist", want, hostName)
		}
		refs = append(refs, ref)
	}
	return c.send(ctx, http.MethodPost, "/hosts/"+url.PathEscape(host.ID), nil, eseries.HostUpdate{PortsToRemove: refs}, nil)
}

func (c *Client) DeleteHost(ctx context.Context, name string) error {
	host, err := c.getHost(ctx, name)
	if err != nil {
		return err
	}
	return c.send(ctx, http.MethodDelete, "/hosts/"+url.PathEscape(host.ID), nil, nil, nil)
}

func (c *Client) hostRefs(ctx context.Context, hostNames []string) ([]string, error) {
	if len(hostNames) == 0 {
		return nil, nil
	}
	var hosts []eseries.Host
	if err := c.getJSON(ctx, "/hosts", &hosts); err != nil {
		return nil, err
	}
	refs := make([]string, 0, len(hostNames))
	for _, name := range hostNames {
		h, err := findByLabel(hosts, func(h eseries.Host) string { return h.Label }, "host", name)
		if err != nil {
			return nil, err
		}
		refs = append(refs, h.ID)
	}
	return refs, nil
}

func (c *Client) CreateHostGroup(ctx context.Context, name string, hostNames []string) error {
	refs, err := c.hostRefs(ctx, hostNames)
	if err != nil {
		return err
	}
	return c.send(ctx, http.MethodPost, "/host-groups", nil, eseries.HostGroupCreate{Name: name, Hosts: refs}, nil)
}

// UpdateHostGroup renames a host group and adds hosts to it.
func (c *Client) UpdateHostGroup(ctx context.Context, name, newName string, addHosts []string) error {
	group, err := c.getHostGroup(ctx, name)
	if err != nil {
		return err
	}
	refs, err := c.hostRefs(ctx, addHosts)
	if err != nil {
		return err
	}
	return c.send(ctx, http.MethodPost, "/host-groups/"+url.PathEscape(group.ID), nil, eseries.HostGroupUpdate{Name: newName, Hosts: refs}, nil)
}

func (c *Client) DeleteHostGroup(ctx context.Context, name string) error {
	group, err := c.getHostGroup(ctx, name)
	if err != nil {
		return err
	}
	return c.send(ctx, http.MethodDelete, "/host-groups/"+url.PathEscape(group.ID), nil, nil, nil)
}
