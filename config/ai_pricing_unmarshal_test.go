package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnmarshalPrizesConfigMapName(t *testing.T) {
	conf, err := Unmarshal(`
ai:
  consumption:
    prices_config_map: my-ai-prices
`)
	require.NoError(t, err)
	t.Cleanup(func() {
		if conf.Credentials != nil {
			conf.Credentials.Close()
		}
	})
	assert.Equal(t, "my-ai-prices", conf.AI.Consumption.PrizesConfigMap)
	require.GreaterOrEqual(t, len(conf.AI.Consumption.ModelPricings), 70)
}
