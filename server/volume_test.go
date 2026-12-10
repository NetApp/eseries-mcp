// © 2026 NetApp Inc., and its contributors

package server

import (
	"testing"

	"github.com/netapp/eseries-mcp/assert"
	"github.com/netapp/eseries-mcp/eseries"
	"github.com/netapp/eseries-mcp/tool"
)

func TestParseSize(t *testing.T) {
	tests := []struct {
		in      string
		want    int64
		wantErr bool
	}{
		{in: "104857600", want: 104857600},
		{in: "100MB", want: 104857600},
		{in: "100m", want: 104857600},
		{in: "1.5GB", want: 1610612736},
		{in: "2T", want: 2199023255552},
		{in: " 1G ", want: 1073741824},
		{in: "10PB", wantErr: true},
		{in: "10 bytes", wantErr: true},
		{in: "abc", wantErr: true},
		{in: "", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := parseSize(tt.in)
			assert.Equal(t, err != nil, tt.wantErr)
			assert.Equal(t, got, tt.want)
		})
	}
}

func TestNewCreateVolume(t *testing.T) {
	got, err := newCreateVolume(tool.VolumeCreate{Pool: "pool1", Name: "vol1", Size: "1GB"})
	assert.Nil(t, err)
	assert.Equal(t, got, eseries.VolumeCreate{Name: "vol1", SizeUnit: "bytes", Size: "1073741824", SegSize: 128})

	_, err = newCreateVolume(tool.VolumeCreate{Pool: "pool1", Name: "vol1", Size: "0"})
	assert.NotNil(t, err)

	_, err = newCreateVolume(tool.VolumeCreate{Name: "vol1", Size: "1GB"})
	assert.NotNil(t, err)
}

func TestValidateName(t *testing.T) {
	assert.Nil(t, validateName("mcptest_vol-1#a"))
	assert.Nil(t, validateName("abcdefghijklmnopqrstuvwxyz1234"))
	assert.NotNil(t, validateName("abcdefghijklmnopqrstuvwxyz12345"))
	assert.NotNil(t, validateName("has space"))
	assert.NotNil(t, validateName("dot.name"))
	assert.NotNil(t, validateName(""))
}

func TestDefaultPortLabels(t *testing.T) {
	ports := []eseries.HostPortCreate{{}, {Label: "mine"}, {}}
	eseries.DefaultPortLabels("host", ports, 2)
	assert.Equal(t, []string{ports[0].Label, ports[1].Label, ports[2].Label}, []string{"host_2", "mine", "host_4"})

	ports = []eseries.HostPortCreate{{}}
	eseries.DefaultPortLabels("a_very_long_host_name_of_30_ch", ports, 1)
	assert.Equal(t, ports[0].Label, "a_very_long_host_name_of_30__1")
}

func TestNormalizePortID(t *testing.T) {
	assert.Equal(t, eseries.NormalizePortID("20:00:00:25:B5:00:00:0F"), "20000025b500000f")
	assert.Equal(t, eseries.NormalizePortID("20-00-00-25-b5-00-00-0f"), "20000025b500000f")
	assert.Equal(t, eseries.NormalizePortID("IQN.2024-01.com.example:host-1"), "iqn.2024-01.com.example:host-1")
}
