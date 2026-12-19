package raytrace

import (
	"fmt"
	"math"
	"testing"

	"github.com/cwbudde/algo-acoustics/acoustics"
	"github.com/cwbudde/algo-acoustics/geometry"
	"github.com/cwbudde/algo-acoustics/scene"
)

// The decay tests trace a small living-room sized shoebox with the same
// absorption and scattering on all six walls.
const (
	decayRoomWidth  = 6.0
	decayRoomDepth  = 4.5
	decayRoomHeight = 2.8

	// decayTolerance is the largest relative difference between the
	// reverberation time of the tracer and its prediction.
	decayTolerance = 0.10
)

// decayCases pairs each wall absorption with a ray count. A shorter decay
// crosses fewer histogram bins and needs more rays for the same scatter of
// the fitted slope; the counts keep the work of the three traces about equal.
var decayCases = []struct {
	absorption float64
	rays       int
}{
	{absorption: 0.05, rays: 1000},
	{absorption: 0.10, rays: 2000},
	{absorption: 0.30, rays: 6000},
}

// TestRayTracerDecayMatchesEyringWithAir checks the decay of the energy
// histogram, band by band, against Eyring's formula with the air term
// (Kuttruff, Room Acoustics, chapter 5):
//
//	T60 = 24 ln(10)/c * V / (-S ln(1 - alpha) + 4 m V)
//
// 24 ln(10)/c is the familiar 0.161 s/m at 343 m/s, and m = alphaAir / 4.343
// is the energy attenuation constant of air in 1/m for a coefficient in dB/m.
//
// Eyring assumes a diffuse field, so the walls scatter here. The tracer met
// the formula within 7 % at scattering coefficients of 0.3 and 1.0: within
// 1 % at an absorption of 0.05, and 5 % to 7 % above it at 0.3.
//
// The prediction uses AlphaAirISO9613_1, which the tracer uses too, so a
// wrong coefficient cancels in that comparison. The 63 Hz band is therefore
// also compared with Eyring's formula without the air term: air takes 0.1
// dB/km to 0.3 dB/km there (ISO 9613-2:1996, Table 2), which shortens a T60
// of 2 s by less than 0.4 %. Before AlphaAirISO9613_1 was corrected the
// tracer gave 0.94 s in that band at an absorption of 0.05, where Eyring
// gives 2.1 s.
func TestRayTracerDecayMatchesEyringWithAir(t *testing.T) {
	t.Parallel()

	scatterings := []float64{0.3, 1.0}
	if testing.Short() {
		scatterings = scatterings[:1]
	}

	for _, scattering := range scatterings {
		for _, tt := range decayCases {
			name := fmt.Sprintf("scattering %g absorption %g", scattering, tt.absorption)

			t.Run(name, func(t *testing.T) {
				t.Parallel()

				hist := traceDecayRoom(t, tt.absorption, scattering, tt.rays)

				for band, freqHz := range acoustics.Octave8.CenterFreqs {
					got := histogramBandT30(hist, band)
					want := eyringT60WithAir(tt.absorption, freqHz)

					t.Logf("%5.0f Hz: T60 = %.3f s, Eyring with air = %.3f s (%+.1f %%)", freqHz, got, want, 100*(got/want-1))

					if math.IsNaN(got) || math.Abs(got-want) > decayTolerance*want {
						t.Errorf("%.0f Hz: T60 = %.3f s, want %.3f s within %.0f %%", freqHz, got, want, 100*decayTolerance)
					}
				}

				got := histogramBandT30(hist, 0)
				want := eyringT60(tt.absorption)

				if math.IsNaN(got) || math.Abs(got-want) > decayTolerance*want {
					t.Errorf("63 Hz: T60 = %.3f s, want Eyring's %.3f s without air within %.0f %%", got, want, 100*decayTolerance)
				}
			})
		}
	}
}

// TestRayTracerDecayOfMirrorWalls covers walls that do not scatter, where
// Eyring's formula does not apply: a ray keeps the magnitude of its direction
// cosines, so it meets the walls at its own rate for ever, and the rays that
// travel along the room outlive the others. The decay bends, and its T60 was
// 19 % to 29 % above Eyring's in this room up to 2 kHz, and less above, where
// the air takes a larger share.
//
// The prediction is the decay of the image sources instead; see
// mirrorWallHistogram. The tracer met it within 3 %.
func TestRayTracerDecayOfMirrorWalls(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping the mirror-wall decay in short mode")
	}

	for _, tt := range decayCases {
		t.Run(fmt.Sprintf("absorption %g", tt.absorption), func(t *testing.T) {
			t.Parallel()

			hist := traceDecayRoom(t, tt.absorption, 0, tt.rays)
			model := mirrorWallHistogram(tt.absorption, hist.Duration, hist.BinDuration)

			for band, freqHz := range acoustics.Octave8.CenterFreqs {
				got := histogramBandT30(hist, band)
				want := histogramBandT30(model, band)
				eyring := eyringT60WithAir(tt.absorption, freqHz)

				t.Logf("%5.0f Hz: T60 = %.3f s, image sources = %.3f s (%+.1f %%), Eyring with air = %.3f s (%+.1f %%)",
					freqHz, got, want, 100*(got/want-1), eyring, 100*(got/eyring-1))

				if math.IsNaN(got) || math.Abs(got-want) > decayTolerance*want {
					t.Errorf("%.0f Hz: T60 = %.3f s, want %.3f s within %.0f %%", freqHz, got, want, 100*decayTolerance)
				}
			}
		})
	}
}

func decayRoomVolume() float64 {
	return decayRoomWidth * decayRoomDepth * decayRoomHeight
}

func decayRoomSurface() float64 {
	return 2 * (decayRoomWidth*decayRoomDepth + decayRoomWidth*decayRoomHeight + decayRoomDepth*decayRoomHeight)
}

// eyringT60 is Eyring's reverberation time without air absorption.
func eyringT60(absorption float64) float64 {
	return 24 * math.Ln10 / acoustics.SpeedOfSound * decayRoomVolume() / (-decayRoomSurface() * math.Log(1-absorption))
}

// eyringT60WithAir adds the absorption of the air at the conditions the
// tracer assumes.
func eyringT60WithAir(absorption, freqHz float64) float64 {
	airDBPerMeter := AlphaAirISO9613_1(freqHz, defaultAirTemperatureC, defaultRelativeHumidity)
	m := airDBPerMeter / (10 * math.Log10(math.E))
	volume := decayRoomVolume()

	return 24 * math.Ln10 / acoustics.SpeedOfSound * volume / (-decayRoomSurface()*math.Log(1-absorption) + 4*m*volume)
}

// traceDecayRoom traces the room with the defaults of RayTracer (bins of
// 10 ms, probabilistic reflection) and no limit on the number of bounces. The
// receiver has a radius of 0.5 m, twice the default: it collects four times
// the hits per ray, which keeps the ray counts and the runtime low. The
// histogram is as long as Eyring's T60 without air, so it holds at least
// 60 dB of the decay of a diffuse field.
func traceDecayRoom(t *testing.T, absorption, scattering float64, rays int) *EnergyHistogram {
	t.Helper()

	bands := acoustics.Octave8.BandCount()
	absorptionByBand := make([]float64, bands)
	scatteringByBand := make([]float64, bands)

	for band := range bands {
		absorptionByBand[band] = absorption
		scatteringByBand[band] = scattering
	}

	sc := &scene.Scene{
		Room: scene.Room{
			Kind: scene.RoomKindShoebox,
			Shoebox: &scene.Shoebox{
				Width:         decayRoomWidth,
				Depth:         decayRoomDepth,
				Height:        decayRoomHeight,
				WallMaterials: [6]string{"wall", "wall", "wall", "wall", "wall", "wall"},
			},
		},
		Materials: map[string]scene.Material{
			"wall": {Name: "wall", AbsorptionByBand: absorptionByBand, ScatteringByBand: scatteringByBand},
		},
		Sources:    []scene.Source{{Position: geometry.Vec3{X: 1.5, Y: 1.2, Z: 1.3}}},
		Receivers:  []scene.Receiver{{Position: geometry.Vec3{X: 4.2, Y: 3.1, Z: 1.6}}},
		BandSpec:   acoustics.Octave8,
		SampleRate: 48000,
	}

	tracer := &RayTracer{
		Config: LaunchConfig{
			NumRays:        rays,
			MaxBounces:     math.MaxInt32,
			MaxTimeSeconds: eyringT60(absorption),
			SpeedOfSound:   acoustics.SpeedOfSound,
		},
		Scene:          sc,
		ReceiverRadius: 0.5,
	}

	hist, err := tracer.Trace()
	if err != nil {
		t.Fatalf("Trace() error = %v", err)
	}

	return hist
}

// histogramBandT30 reads the reverberation time of one band from the energy
// histogram: backward integration (Schroeder), then a least-squares line
// through the points between -5 dB and -35 dB, extrapolated to 60 dB.
func histogramBandT30(hist *EnergyHistogram, band int) float64 {
	remaining := make([]float64, len(hist.Bins)+1)
	for index := len(hist.Bins) - 1; index >= 0; index-- {
		remaining[index] = remaining[index+1] + hist.Bins[index].BandEnergy[band]
	}

	if remaining[0] <= 0 {
		return math.NaN()
	}

	var count, sumT, sumL, sumTT, sumTL float64

	for index := range hist.Bins {
		if remaining[index] <= 0 {
			break
		}

		level := 10 * math.Log10(remaining[index]/remaining[0])
		if level > -5 || level < -35 {
			continue
		}

		timeSeconds := float64(index) * hist.BinDuration
		count++
		sumT += timeSeconds
		sumL += level
		sumTT += timeSeconds * timeSeconds
		sumTL += timeSeconds * level
	}

	slope := (count*sumTL - sumT*sumL) / (count*sumTT - sumT*sumT)

	return -60 / slope
}

// mirrorWallHistogram is the decay that geometrical acoustics predicts for the
// room with specular walls. The image sources of a shoebox fill space evenly.
// The one in direction d at distance c*t has been reflected
// c*t*(|dx|/width + |dy|/depth + |dz|/height) times, so the energy that
// arrives at time t is the mean over all directions of (1 - alpha) to that
// power, times the loss in the air over c*t.
func mirrorWallHistogram(absorption, duration, binDuration float64) *EnergyHistogram {
	freqs := acoustics.Octave8.CenterFreqs
	hist := NewEnergyHistogram(duration, binDuration, len(freqs))
	directions := FibonacciSphere(4000)
	c := acoustics.SpeedOfSound

	for index := range hist.Bins {
		timeSeconds := (float64(index) + 0.5) * binDuration

		var walls float64

		for _, d := range directions {
			reflections := c * timeSeconds * (math.Abs(d.X)/decayRoomWidth + math.Abs(d.Y)/decayRoomDepth + math.Abs(d.Z)/decayRoomHeight)
			walls += math.Pow(1-absorption, reflections)
		}

		for band, freqHz := range freqs {
			airDBPerMeter := AlphaAirISO9613_1(freqHz, defaultAirTemperatureC, defaultRelativeHumidity)
			hist.Bins[index].BandEnergy[band] = walls * math.Pow(10, -airDBPerMeter*c*timeSeconds/10)
		}
	}

	return hist
}
