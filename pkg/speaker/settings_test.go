package speaker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func str(s string) *string { return &s }

func TestSettingsValidationAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "speaker.json")
	st := OpenStore(path)
	assert.False(t, st.Get().Configured())

	// Nothing is saved for a value that fails
	for _, bad := range []string{"", "abc", "has space1", "../etc/passwd", strings.Repeat("A", 33), "L151/EW1"} {
		assert.Error(t, st.Set(str(bad), nil), "serial %q", bad)
	}
	for _, bad := range []string{"", " ", " padded", "padded ", "line\nbreak", "nul\x00", strings.Repeat("t", maxToken+1)} {
		assert.Error(t, st.Set(nil, str(bad)), "token %q", bad)
	}
	assert.False(t, st.Get().Configured())
	_, err := os.Stat(path)
	assert.True(t, os.IsNotExist(err), "a failed Set writes nothing")

	require.NoError(t, st.Set(str("L151TEST0001"), str("tok:en")))
	assert.True(t, st.Get().Configured())

	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(), "the token is in this file")

	// A new Store reads it back
	again := OpenStore(path)
	assert.Equal(t, st.Get(), again.Get())

	// nil leaves a field as it is
	require.NoError(t, st.Set(nil, str("another")))
	assert.Equal(t, "L151TEST0001", st.Get().Serial)
	assert.Equal(t, "another", st.Get().Token)
}

func TestSettingsChangedOnlyWhenSomethingChanges(t *testing.T) {
	st := OpenStore(filepath.Join(t.TempDir(), "speaker.json"))
	require.NoError(t, st.Set(str("L151TEST0001"), str("one")))

	changed := st.Changed()
	require.NoError(t, st.Set(str("L151TEST0001"), str("one")))
	select {
	case <-changed:
		t.Fatal("setting the same values signalled a change")
	default:
	}

	require.NoError(t, st.Set(nil, str("two")))
	select {
	case <-changed:
	default:
		t.Fatal("a new token didn't signal a change")
	}

	changed = st.Changed()
	require.NoError(t, st.Clear())
	select {
	case <-changed:
	default:
		t.Fatal("clearing didn't signal a change")
	}
	assert.False(t, st.Get().Configured())
	assert.NoError(t, st.Clear(), "clearing twice is fine")
}

func TestOpenStoreWithAnUnreadableFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "speaker.json")
	require.NoError(t, os.WriteFile(path, []byte("{not json"), 0o600))
	assert.False(t, OpenStore(path).Get().Configured(), "a bad file means no speaker, not a crash")
}

func TestTokenMatches(t *testing.T) {
	set := Settings{Serial: "L151TEST0001", Token: "right"}
	assert.True(t, set.tokenMatches("right"))
	assert.False(t, set.tokenMatches("wrong"))
	assert.False(t, set.tokenMatches(""))
	assert.False(t, Settings{}.tokenMatches(""), "no token set matches nothing, not even an empty one")
}

func TestBearerToken(t *testing.T) {
	assert.Equal(t, "abc", bearerToken("token: abc"))
	assert.Equal(t, "abc", bearerToken("Token:   abc "))
	assert.Equal(t, "", bearerToken("Bearer abc"))
	assert.Equal(t, "", bearerToken("token:"))
	assert.Equal(t, "", bearerToken(""))
	assert.Equal(t, "", bearerToken("tok"))
}
