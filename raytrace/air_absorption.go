package raytrace

import "math"

const (
	defaultAirTemperatureC  = 20.0
	defaultRelativeHumidity = 0.5
	defaultAirPressureKPa   = 101.325
	referenceTemperatureK   = 293.15
	referencePressureKPa    = 101.325
	triplePointTemperatureK = 273.16
)

// AlphaAirISO9613_1 returns the pure-tone attenuation coefficient of
// atmospheric absorption in dB/m, at an air pressure of one standard
// atmosphere (101.325 kPa). Temperature is in degrees Celsius and relative
// humidity is a fraction in [0, 1]; values outside that range are clamped.
//
// It implements ISO 9613-1:1993: equations (3) and (4) for the relaxation
// frequencies of oxygen and nitrogen, equation (5) for the coefficient, and
// Annex B for the molar concentration of water vapour from the relative
// humidity. It does not deviate from the standard. The tests compare it with
// Table 1 of the standard.
//
// Two conventions of the standard are easy to get wrong. The molar
// concentration h is a percentage, and Annex B derives it from the relative
// humidity in percent, so the fraction taken here is multiplied by 100. And
// each relaxation term of equation (5) is 1/(fr + f²/fr): it has the unit of
// seconds and is not the dimensionless fr/(fr + f²/fr).
//
// The standard states an accuracy of ±10 % for 0.05 % to 5 % water vapour,
// -20 °C to +50 °C and, at this pressure, 40 Hz to 1 MHz.
func AlphaAirISO9613_1(frequencyHz, temperatureC, relativeHumidity float64) float64 {
	if frequencyHz <= 0 {
		return 0
	}

	temperatureK := temperatureC + 273.15
	if temperatureK <= 0 {
		return 0
	}

	relativeHumidity = clamp01(relativeHumidity)

	pressureKPa := defaultAirPressureKPa
	if pressureKPa <= 0 {
		pressureKPa = referencePressureKPa
	}

	// Annex B: saturation vapour pressure over liquid water, and from it the
	// molar concentration of water vapour h in percent.
	satPressure := referencePressureKPa * math.Pow(10, -6.8346*math.Pow(triplePointTemperatureK/temperatureK, 1.261)+4.6151)
	h := 100 * relativeHumidity * satPressure / pressureKPa

	frO := pressureKPa / referencePressureKPa * (24.0 + 4.04e4*h*(0.02+h)/(0.391+h))
	frN := pressureKPa / referencePressureKPa * math.Pow(temperatureK/referenceTemperatureK, -0.5) *
		(9.0 + 280.0*h*math.Exp(-4.170*(math.Pow(temperatureK/referenceTemperatureK, -1.0/3.0)-1.0)))

	temperatureRatio := temperatureK / referenceTemperatureK
	classical := 1.84e-11 * (referencePressureKPa / pressureKPa) * math.Sqrt(temperatureRatio)
	oxygen := 0.01275 * math.Exp(-2239.1/temperatureK) / (frO + (frequencyHz*frequencyHz)/frO)
	nitrogen := 0.1068 * math.Exp(-3352.0/temperatureK) / (frN + (frequencyHz*frequencyHz)/frN)

	return 8.686 * frequencyHz * frequencyHz * (classical + math.Pow(temperatureRatio, -2.5)*(oxygen+nitrogen))
}

func attenuateEnergyByAir(energy []float64, bandFreqs []float64, distanceMeters float64) []float64 {
	if len(energy) == 0 || distanceMeters <= 0 {
		return cloneEnergy(energy)
	}

	out := cloneEnergy(energy)
	for i := range out {
		freqHz := float64(i)
		if i < len(bandFreqs) {
			freqHz = bandFreqs[i]
		}

		alpha := AlphaAirISO9613_1(freqHz, defaultAirTemperatureC, defaultRelativeHumidity)
		out[i] *= math.Pow(10, -alpha*distanceMeters/10)
	}

	return out
}
