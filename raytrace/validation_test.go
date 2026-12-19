package raytrace

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/cwbudde/algo-acoustics/acoustics"
	"github.com/cwbudde/algo-acoustics/geometry"
	"github.com/cwbudde/algo-acoustics/metrics"
	"github.com/cwbudde/algo-acoustics/scene"
)

type metricWindow struct {
	min float64
	max float64
}

type measuredMetrics struct {
	edt float64
	t30 float64
	c80 float64
	d50 float64
}

func TestRayTracerScatteringChangesLateDecay(t *testing.T) {
	t.Parallel()

	// The walls absorb 0.3 here, not the 0.05 this test used before: the 40
	// bounces of this test then take 62 dB out of a ray, so the bounce limit
	// does not cut the part of the decay that T30 is read from. At 0.05 they
	// take 9 dB, and the room needs 4 s to 10 s for 60 dB where the test
	// traces 6 s.
	const absorption = 0.3

	specular := validationRoomSceneWithAbsorption(0, absorption)
	diffuse := validationRoomSceneWithAbsorption(1, absorption)

	config := LaunchConfig{
		NumRays:        100000,
		MaxBounces:     40,
		MaxTimeSeconds: 6,
		SpeedOfSound:   acoustics.SpeedOfSound,
	}

	specMetrics := traceSceneMetrics(t, specular, config, 4.0)
	diffMetrics := traceSceneMetrics(t, diffuse, config, 4.0)

	// Mirror walls keep the rays that travel along the room and seldom meet a
	// wall, so the room decays more slowly than with scattering walls, which
	// bring it close to Eyring's 1.42 s (see TestRayTracerDecayOfMirrorWalls).
	// The tracer gave a T30 of 2.43 s against 1.49 s.
	//
	// This test used to assert that the EDT is longer with scattering. That
	// held at an absorption of 0.05 while AlphaAirISO9613_1 was far too large
	// (0.65 s against 1.03 s). With the corrected coefficient it holds at
	// neither absorption: the EDT is 1.79 s with mirror walls and 1.47 s with
	// scattering ones.
	if diffMetrics.t30 >= specMetrics.t30 {
		t.Fatalf("T30 with scattering = %v, want less than the T30 with mirror walls %v", diffMetrics.t30, specMetrics.t30)
	}

	specTail := tailEnergyAfter(specular, config, 4.0, 0.08)

	diffTail := tailEnergyAfter(diffuse, config, 4.0, 0.08)
	if math.Abs(diffTail-specTail) <= 1e-6 {
		t.Fatalf("late-tail energy unchanged between specular and diffuse cases: spec=%g diffuse=%g", specTail, diffTail)
	}
}

func TestRayTracerT30ConvergesWithMoreRays(t *testing.T) {
	t.Parallel()

	// The walls absorb 0.3 and the receiver has a radius of 4 m, where this
	// test used 0.05 and 1 m. Both changes follow from the corrected
	// AlphaAirISO9613_1. At 0.05 the room now needs 4 s to 10 s for 60 dB,
	// so the 40 bounces and the 6 s of this test cut the decay and the "T30"
	// was that of the cut (5.8 s). At 0.3 the decay fits, but a receiver of
	// 1 m in 12 000 m³ catches too few of 1000 rays in the range T30 is read
	// from: the error against 100 000 rays was 21.8 % at 1000 rays and
	// 11.2 % at 10 000. With 4 m it is 3.5 % and 1.1 % (T30 2.519 s, 2.460 s
	// and 2.433 s).
	const (
		absorption     = 0.3
		receiverRadius = 4.0
	)

	sc := validationRoomSceneWithAbsorption(0, absorption)
	counts := []int{1000, 10000, 100000}
	values := make([]float64, len(counts))

	for i, rays := range counts {
		values[i] = traceSceneMetrics(t, sc, LaunchConfig{
			NumRays:        rays,
			MaxBounces:     40,
			MaxTimeSeconds: 6,
			SpeedOfSound:   acoustics.SpeedOfSound,
		}, receiverRadius).t30
	}

	baseline := values[len(values)-1]
	if baseline <= 0 || math.IsNaN(baseline) || math.IsInf(baseline, 0) {
		t.Fatalf("baseline T30 = %v, want positive finite", baseline)
	}

	// Monte Carlo sampling error decreases as O(1/sqrt(N)). Permit 6 % at
	// the coarsest 1k-ray estimate, tighten that bound with ray count, and
	// independently require the observed error to decrease. The 6 % is a
	// regression bound, about 1.7 times the measured error; it was 3 % for
	// the scenario this test had before.
	previousRelative := math.Inf(1)

	for i, got := range values[:len(values)-1] {
		relative := math.Abs(got-baseline) / baseline
		tolerance := 0.06 * math.Sqrt(float64(counts[0])/float64(counts[i]))

		if relative > tolerance {
			t.Fatalf("T30 at %d rays = %v, baseline = %v, rel diff = %.3f > %.3f", counts[i], got, baseline, relative, tolerance)
		}

		if relative >= previousRelative {
			t.Fatalf("T30 relative error did not decrease at %d rays: %.3f >= %.3f", counts[i], relative, previousRelative)
		}

		previousRelative = relative
	}
}

// TestCorpusMetricsStayInExpectedRanges holds regression envelopes around the
// values the tracer gives for the corpus rooms, not measured or third-party
// data. The windows are about 20 % around the T30, 3 dB around the C80 and
// 0.05 around the D50 that follow from the corrected AlphaAirISO9613_1:
//
//	room      T30 (s)         C80 (dB)        D50
//	control   0.32 -> 0.49    16.4 -> 11.1    0.91 -> 0.82
//	lecture   0.64 -> 1.39     5.8 -> -0.7    0.57 -> 0.29
//	PA        0.51 -> 1.09     9.7 ->  3.8    0.78 -> 0.56
//
// The 40 bounces of this test end the rays of the lecture and the PA room
// before their decay is over: without a bounce limit their T30 is 2.23 s and
// 1.25 s (control room: 0.51 s). The envelopes hold the limited values.
func TestCorpusMetricsStayInExpectedRanges(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		fixture string
		t30     metricWindow
		c80     metricWindow
		d50     metricWindow
	}{
		{name: "control room", fixture: "control_room.json", t30: metricWindow{0.39, 0.59}, c80: metricWindow{8, 14}, d50: metricWindow{0.76, 0.87}},
		{name: "lecture room", fixture: "lecture_room.json", t30: metricWindow{1.11, 1.66}, c80: metricWindow{-3.5, 2.5}, d50: metricWindow{0.23, 0.35}},
		{name: "pa room", fixture: "pa_room.json", t30: metricWindow{0.87, 1.31}, c80: metricWindow{1, 7}, d50: metricWindow{0.50, 0.61}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			fixture := filepath.Join("..", "testdata", "rooms", tt.fixture)

			sc, err := scene.LoadSceneFile(fixture)
			if err != nil {
				t.Fatalf("LoadSceneFile(%q) error = %v", fixture, err)
			}

			metrics := traceSceneMetrics(t, sc, LaunchConfig{
				NumRays:        100000,
				MaxBounces:     40,
				MaxTimeSeconds: 6,
				SpeedOfSound:   acoustics.SpeedOfSound,
			}, 3.0)

			assertWithinWindow(t, "T30", metrics.t30, tt.t30)
			assertWithinWindow(t, "C80", metrics.c80, tt.c80)
			assertWithinWindow(t, "D50", metrics.d50, tt.d50)
		})
	}
}

func validationRoomSceneWithAbsorption(scattering, absorption float64) *scene.Scene {
	material := scene.Material{Name: "m", AbsorptionByBand: []float64{absorption, absorption, absorption, absorption, absorption, absorption}}
	for i := range material.Scattering {
		material.Scattering[i] = scattering
	}

	return &scene.Scene{
		Room: scene.Room{
			Kind: scene.RoomKindShoebox,
			Shoebox: &scene.Shoebox{
				Width:  40,
				Depth:  30,
				Height: 10,
				WallMaterials: [6]string{
					"m", "m", "m", "m", "m", "m",
				},
			},
		},
		Materials:  map[string]scene.Material{"m": material},
		Sources:    []scene.Source{{Position: geometry.Vec3{X: 3, Y: 3, Z: 2}, GainDB: 0}},
		Receivers:  []scene.Receiver{{Position: geometry.Vec3{X: 37, Y: 27, Z: 2}}},
		BandSpec:   acoustics.Octave6,
		SampleRate: 48000,
	}
}

func traceSceneMetrics(t *testing.T, sc *scene.Scene, cfg LaunchConfig, receiverRadius float64) measuredMetrics {
	t.Helper()

	tracer := &RayTracer{Config: cfg, Scene: sc, ReceiverRadius: receiverRadius}

	hist, err := tracer.Trace()
	if err != nil {
		t.Fatalf("Trace() error = %v", err)
	}

	buf := hist.ToLateMono(sc.SampleRate)

	edt, err := metrics.EDT(buf)
	if err != nil {
		t.Fatalf("EDT() error = %v", err)
	}

	t30, err := metrics.T30(buf)
	if err != nil {
		t.Fatalf("T30() error = %v", err)
	}

	c80, err := metrics.C80(buf)
	if err != nil {
		t.Fatalf("C80() error = %v", err)
	}

	d50, err := metrics.D50(buf)
	if err != nil {
		t.Fatalf("D50() error = %v", err)
	}

	return measuredMetrics{edt: edt, t30: t30, c80: c80, d50: d50}
}

func tailEnergyAfter(sc *scene.Scene, cfg LaunchConfig, receiverRadius float64, earlySeconds float64) float64 {
	tracer := &RayTracer{Config: cfg, Scene: sc, ReceiverRadius: receiverRadius}

	hist, err := tracer.Trace()
	if err != nil {
		return math.NaN()
	}

	var tail float64

	for binIndex, bin := range hist.Bins {
		binTime := float64(binIndex) * hist.BinDuration
		if binTime <= earlySeconds {
			continue
		}

		for _, energy := range bin.BandEnergy {
			tail += energy
		}
	}

	return tail
}

func assertWithinWindow(t *testing.T, name string, value float64, window metricWindow) {
	t.Helper()

	if math.IsNaN(value) || math.IsInf(value, 0) {
		t.Fatalf("%s = %v, want finite", name, value)
	}

	if value < window.min || value > window.max {
		t.Fatalf("%s = %v, want within [%.3f, %.3f]", name, value, window.min, window.max)
	}
}
