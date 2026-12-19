package raytrace

import (
	"fmt"
	"math"
	"testing"
)

// isoOctaveMidbandHz returns the exact midband frequencies of the octave bands
// 63 Hz to 8 kHz, fm = 1000 * 10^(3k/10) for k = -4..3 (ISO 9613-1:1993,
// equation (6) with b = 1). The standard computes its tables at these
// frequencies and labels the rows with the nominal ("preferred") values.
func isoOctaveMidbandHz() [8]float64 {
	var out [8]float64
	for i := range out {
		out[i] = 1000 * math.Pow(10, 0.3*float64(i-4))
	}

	return out
}

// halfUnitOfThirdDigit is the rounding of a value printed with three
// significant digits: half a unit of the last printed digit.
func halfUnitOfThirdDigit(value float64) float64 {
	return 0.5 * math.Pow(10, math.Floor(math.Log10(value))-2)
}

// TestAlphaAirISO9613_1MatchesPublishedTables compares the coefficient with the
// values the standard itself prints, in dB/km, for the octave bands 63 Hz to
// 8 kHz.
//
// Sources:
//
//   - ISO 9613-1:1993, Table 1 (pure-tone attenuation coefficients at one
//     standard atmosphere), parts (a) -20 °C, (e) 0 °C, (g) 10 °C and (h) 15 °C.
//     Three significant digits. Read from the public preview of the standard
//     at standards.iteh.ai (sample of ISO 9613-1:1993, pages 5 to 8).
//   - ISO 9613-2:1996, Table 2 (atmospheric attenuation coefficient for octave
//     bands of noise), rows 20 °C / 70 % and 30 °C / 70 %. One decimal place.
//     Its other four rows are the Table 1 values above, rounded.
//
// Both tables are computed at the exact midband frequencies (note 5 of clause
// 6.4 of ISO 9613-1), not at the nominal ones that head the rows, so the test
// evaluates the function at the exact frequencies. The tolerance is then the
// rounding of the table alone: half a unit of the last printed digit.
func TestAlphaAirISO9613_1MatchesPublishedTables(t *testing.T) {
	t.Parallel()

	oneDecimal := func(float64) float64 { return 0.05 }

	tests := []struct {
		source       string
		temperatureC float64
		humidityPct  float64
		wantDBPerKm  [8]float64
		tolerance    func(want float64) float64
	}{
		{"ISO 9613-1 Table 1(a)", -20, 80, [8]float64{0.155, 0.439, 1.46, 4.76, 11.7, 19.0, 24.0, 32.0}, halfUnitOfThirdDigit},
		{"ISO 9613-1 Table 1(e)", 0, 50, [8]float64{0.181, 0.411, 0.821, 2.08, 6.83, 23.8, 71.0, 147}, halfUnitOfThirdDigit},
		{"ISO 9613-1 Table 1(g)", 10, 70, [8]float64{0.122, 0.411, 1.04, 1.93, 3.66, 9.66, 32.8, 117}, halfUnitOfThirdDigit},
		{"ISO 9613-1 Table 1(h)", 15, 20, [8]float64{0.272, 0.647, 1.22, 2.70, 8.17, 28.2, 88.8, 202}, halfUnitOfThirdDigit},
		{"ISO 9613-1 Table 1(h)", 15, 50, [8]float64{0.142, 0.479, 1.22, 2.24, 4.16, 10.8, 36.2, 129}, halfUnitOfThirdDigit},
		{"ISO 9613-1 Table 1(h)", 15, 80, [8]float64{0.0927, 0.343, 1.07, 2.40, 4.15, 8.31, 23.7, 82.8}, halfUnitOfThirdDigit},
		{"ISO 9613-2 Table 2", 20, 70, [8]float64{0.1, 0.3, 1.1, 2.8, 5.0, 9.0, 22.9, 76.6}, oneDecimal},
		{"ISO 9613-2 Table 2", 30, 70, [8]float64{0.1, 0.3, 1.0, 3.1, 7.4, 12.7, 23.1, 59.3}, oneDecimal},
	}

	nominalHz := [8]int{63, 125, 250, 500, 1000, 2000, 4000, 8000}
	midbandHz := isoOctaveMidbandHz()

	for _, tt := range tests {
		name := fmt.Sprintf("%s %g C %g pct", tt.source, tt.temperatureC, tt.humidityPct)

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for band, want := range tt.wantDBPerKm {
				got := 1000 * AlphaAirISO9613_1(midbandHz[band], tt.temperatureC, tt.humidityPct/100)

				// The slack of 1e-9 relative only absorbs floating-point noise
				// at an exact rounding boundary.
				tolerance := tt.tolerance(want) * (1 + 1e-9)
				if math.Abs(got-want) > tolerance {
					t.Errorf("%d Hz: alpha = %.5g dB/km, want %g dB/km within %g", nominalHz[band], got, want, tolerance)
				}
			}
		})
	}
}

// TestAlphaAirISO9613_1Inputs pins the units of the exported function: dB/m,
// degrees Celsius, and relative humidity as a fraction that is clamped to
// [0, 1].
func TestAlphaAirISO9613_1Inputs(t *testing.T) {
	t.Parallel()

	if got := AlphaAirISO9613_1(0, 20, 0.5); got != 0 {
		t.Errorf("alpha at 0 Hz = %g, want 0", got)
	}

	if got := AlphaAirISO9613_1(1000, -300, 0.5); got != 0 {
		t.Errorf("alpha below absolute zero = %g, want 0", got)
	}

	saturated := AlphaAirISO9613_1(1000, 20, 1)
	if got := AlphaAirISO9613_1(1000, 20, 50); got != saturated {
		t.Errorf("alpha at humidity 50 (out of range) = %g, want the saturated value %g", got, saturated)
	}

	// Air at room conditions absorbs a few dB per kilometre at 1 kHz
	// (ISO 9613-2:1996, Table 2: 5.0 dB/km at 20 °C and 70 %). A humidity
	// taken as a percentage where the formula wants a fraction, or the
	// reverse, misses this by more than an order of magnitude.
	if got := 1000 * AlphaAirISO9613_1(1000, 20, 0.5); got < 3 || got > 7 {
		t.Errorf("alpha at 1 kHz, 20 C, 50 %% = %g dB/km, want within [3, 7]", got)
	}

	// The coefficient grows with frequency over the audio range.
	previous := 0.0

	for _, freqHz := range isoOctaveMidbandHz() {
		got := AlphaAirISO9613_1(freqHz, defaultAirTemperatureC, defaultRelativeHumidity)
		if got <= previous {
			t.Errorf("alpha at %.0f Hz = %g dB/m, want more than %g at the band below", freqHz, got, previous)
		}

		previous = got
	}
}

func TestAirAbsorptionAttenuatesOverDistance(t *testing.T) {
	t.Parallel()

	const distance = 50.0

	energy := []float64{1}

	attenuated := attenuateEnergyByAir(energy, []float64{4000}, distance)
	if len(attenuated) != 1 {
		t.Fatalf("attenuated length = %d, want 1", len(attenuated))
	}

	attenuationDB := 10 * math.Log10(energy[0]/attenuated[0])

	// The coefficient is a level drop per metre, so the energy loses
	// alpha * distance decibels. Its value is pinned by the table test above.
	want := distance * AlphaAirISO9613_1(4000, defaultAirTemperatureC, defaultRelativeHumidity)
	if math.Abs(attenuationDB-want) > 1e-9 {
		t.Fatalf("attenuation at 4 kHz over %g m = %g dB, want %g dB", distance, attenuationDB, want)
	}
}
