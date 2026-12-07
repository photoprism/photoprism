package safe

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsMetadataAddr(t *testing.T) {
	t.Run("Listed", func(t *testing.T) {
		listed := []string{
			"169.254.169.254", "169.254.170.2", "169.254.170.23", "fd00:ec2::254", "fd00:ec2::23", "168.63.129.16",
			"fd20:ce::254", "fe80::a9fe:a9fe", "169.254.42.42", "fd00:42::42", "169.254.0.23", "100.100.100.200",
			"fd00:c1::a9fe:a9fe", "fd00:a9fe:a9fe::1",
		}
		require.Len(t, metadataAddrs, len(listed))
		for _, s := range listed {
			assert.True(t, IsMetadataAddr(netip.MustParseAddr(s)), s)
		}
	})
	t.Run("Forms", func(t *testing.T) {
		for _, s := range []string{
			"::ffff:169.254.169.254",
			"fe80::a9fe:a9fe%eth0",
			"64:ff9b::a83f:8110",
			"64:ff9b::6464:64c8",
			"2002:a83f:8110::1",
			"2002:a9fe:a9fe::",
			"::169.254.169.254",
			"::a83f:8110",
			"::ffff:0:169.254.169.254",
			"::ffff:0:6464:64c8",
		} {
			assert.True(t, IsMetadataAddr(netip.MustParseAddr(s)), s)
		}
	})
	t.Run("Other", func(t *testing.T) {
		for _, s := range []string{"169.254.169.253", "192.168.1.10", "8.8.8.8", "64:ff9b::808:808", "2002:808:808::1", "fe80::1", "::", "::1", "::8.8.8.8", "::ffff:0:8.8.8.8", "64:ff9b:1::a9fe:a9fe"} {
			assert.False(t, IsMetadataAddr(netip.MustParseAddr(s)), s)
		}
		assert.False(t, IsMetadataAddr(netip.Addr{}))
	})
}

func TestDisallowedAddr_Metadata(t *testing.T) {
	// Every metadata address is refused, also those outside private and link-local ranges.
	for _, s := range []string{"168.63.129.16", "::ffff:168.63.129.16", "64:ff9b::a83f:8110", "2002:a83f:8110::1", "100.100.100.200"} {
		assert.True(t, disallowedAddr(netip.MustParseAddr(s)), s)
	}

	assert.False(t, disallowedAddr(netip.MustParseAddr("168.63.129.17")))
	assert.NoError(t, checkHost("168.63.129.17"))
	assert.ErrorIs(t, checkHost("168.63.129.16"), ErrPrivateIP)
}
