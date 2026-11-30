package env

import (
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/core"
)

// [R5] A clear sky at 22:28 is a clear night, never "Sunny".
func TestSkyWordFollowsTheTimeOfDay(t *testing.T) {
	for _, c := range []struct {
		time  float32
		light float32
		w     core.Weather
		want  string
	}{
		{22.47, 0, core.WeatherSunny, "Clear night"},
		{2, 0, core.WeatherSunny, "Clear night"},
		{12, 1, core.WeatherSunny, "Sunny"},
		{12, 1, core.WeatherRain, "Rain"},
		{23, 0, core.WeatherCloudy, "Cloudy"},
	} {
		if got := SkyWord(core.Env{Time: c.time, Light: c.light, Weather: c.w}); got != c.want {
			t.Errorf("%.2f h, weather %v: %q, want %q", c.time, c.w, got, c.want)
		}
	}
}
