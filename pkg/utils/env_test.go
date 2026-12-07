package utils

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestEnvVarList(t *testing.T) {
	t.Setenv("NANIT_TEST_LIST", " https://a.example.com , ,https://b.example.com:8443,")
	assert.Equal(t, []string{"https://a.example.com", "https://b.example.com:8443"}, EnvVarList("NANIT_TEST_LIST"))

	t.Setenv("NANIT_TEST_LIST", "")
	assert.Empty(t, EnvVarList("NANIT_TEST_LIST"))
	assert.Empty(t, EnvVarList("NANIT_TEST_LIST_UNSET"))
}
