package speaker

import (
	"crypto/tls"
	"crypto/x509"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEnsureCert(t *testing.T) {
	dir := t.TempDir()
	cert, key := filepath.Join(dir, "sub", "speaker.crt"), filepath.Join(dir, "sub", "speaker.key")
	require.NoError(t, EnsureCert(cert, key))

	pair, err := tls.LoadX509KeyPair(cert, key)
	require.NoError(t, err, "the pair loads")
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	require.NoError(t, err)
	assert.Equal(t, []string{Hostname}, leaf.DNSNames)
	assert.True(t, leaf.NotAfter.After(time.Now().Add(5*365*24*time.Hour)), "valid for years")

	info, err := os.Stat(key)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	// A second call keeps what is there
	before, err := os.ReadFile(cert)
	require.NoError(t, err)
	require.NoError(t, EnsureCert(cert, key))
	after, err := os.ReadFile(cert)
	require.NoError(t, err)
	assert.Equal(t, before, after)
}

// One file without the other is left alone, and is an error
func TestEnsureCertNeverReplacesHalfAPair(t *testing.T) {
	dir := t.TempDir()
	cert, key := filepath.Join(dir, "a.crt"), filepath.Join(dir, "a.key")
	require.NoError(t, os.WriteFile(key, []byte("someone's key"), 0o600))

	assert.Error(t, EnsureCert(cert, key))
	got, err := os.ReadFile(key)
	require.NoError(t, err)
	assert.Equal(t, "someone's key", string(got))
	_, err = os.Stat(cert)
	assert.True(t, os.IsNotExist(err))
}
