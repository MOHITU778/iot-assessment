package sim

import (
	"math"
	"math/rand/v2"
	"time"
)

// ou is an Ornstein–Uhlenbeck process: mean-reverting random noise. Unlike a
// plain random walk it never drifts off to absurd values, and unlike i.i.d.
// noise successive samples are strongly correlated, so the signal is smooth.
type ou struct {
	x     float64
	theta float64 // mean-reversion rate (1/s)
	sigma float64 // volatility
}

func (o *ou) step(dt float64, rng *rand.Rand) float64 {
	o.x += -o.theta*o.x*dt + o.sigma*math.Sqrt(dt)*rng.NormFloat64()
	return o.x
}

// newOU builds a process with correlation time tau and stationary std-dev sd.
func newOU(tau time.Duration, sd float64) ou {
	theta := 1 / tau.Seconds()
	return ou{theta: theta, sigma: sd * math.Sqrt(2*theta)}
}

// Climate produces smoothly varying ambient readings for one site:
//
//	temp     = base + diurnal(local solar time) + slow OU noise
//	humidity = base − k·(temp anomaly) + own OU noise
//
// Humidity is anti-correlated with temperature, as relative humidity is in reality.
type Climate struct {
	baseTemp   float64
	diurnalAmp float64
	baseHum    float64
	lon        float64
	tempNoise  ou
	humNoise   ou
	rng        *rand.Rand
	last       time.Time
}

func NewClimate(lat, lon float64, rng *rand.Rand) *Climate {
	return &Climate{
		// Warmer near the equator, cooler towards the poles, plus site variation.
		baseTemp:   30 - 0.35*math.Max(0, math.Abs(lat)-10) + rng.Float64()*4 - 2,
		diurnalAmp: 3 + rng.Float64()*3,
		baseHum:    45 + rng.Float64()*25,
		lon:        lon,
		tempNoise:  newOU(10*time.Minute, 0.8),
		humNoise:   newOU(8*time.Minute, 3),
		rng:        rng,
	}
}

// Sample advances the model to t and returns (°C, %RH) rounded to 2 decimals.
func (c *Climate) Sample(t time.Time) (float64, float64) {
	dt := 5.0
	if !c.last.IsZero() {
		dt = math.Max(t.Sub(c.last).Seconds(), 0.001)
	}
	c.last = t

	// Local solar hour from longitude (15° per hour); temperature peaks ~15:00.
	utc := t.UTC()
	hour := float64(utc.Hour()) + float64(utc.Minute())/60 + float64(utc.Second())/3600 + c.lon/15
	diurnal := c.diurnalAmp * math.Sin(2*math.Pi*(hour-9)/24)

	anomaly := diurnal + c.tempNoise.step(dt, c.rng)
	temp := c.baseTemp + anomaly
	hum := c.baseHum - 2.5*anomaly + c.humNoise.step(dt, c.rng)
	return round2(temp), round2(clamp(hum, 5, 100))
}

func clamp(v, lo, hi float64) float64 { return math.Min(math.Max(v, lo), hi) }

func round2(v float64) float64 { return math.Round(v*100) / 100 }
