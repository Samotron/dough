package dough

import (
	"fmt"
	"math"
)

type SoilParams struct {
	Reference                    string  `json:"Reference"`
	UnitWeight                   float64 `json:"unit_weight"`
	PhiPrime                     float64 `json:"phi_prime"`
	CPrime                       float64 `json:"c_prime"`
	YoungsModulus                float64 `json:"youngs_modulus"`
	ModulusVolumeCompressibility float64 `json:"modulus_volume_compressibility"`
	PoissonsRatio                float64 `json:"poissons_ratio"`
	UndrainedShearStrength       float64 `json:"undrained_shear_strength"`
}

// NewSoilParams creates and validates a new SoilParams instance
func NewSoilParams(reference string, unitWeight, phiPrime, cPrime, youngsModulus, poissonsRatio float64) (*SoilParams, error) {
	s := &SoilParams{
		Reference:     reference,
		UnitWeight:    unitWeight,
		PhiPrime:      phiPrime,
		CPrime:        cPrime,
		YoungsModulus: youngsModulus,
		PoissonsRatio: poissonsRatio,
	}

	if err := s.Validate(); err != nil {
		return nil, err
	}

	return s, nil
}

// Validate checks if soil parameters are within acceptable ranges
func (s SoilParams) Validate() error {
	if s.UnitWeight <= 0 {
		return fmt.Errorf("unit weight must be positive, got %f", s.UnitWeight)
	}
	if s.PhiPrime < 0 || s.PhiPrime > math.Pi/2 {
		return fmt.Errorf("friction angle must be between 0 and π/2, got %f", s.PhiPrime)
	}
	if s.CPrime < 0 {
		return fmt.Errorf("cohesion must be non-negative, got %f", s.CPrime)
	}
	if s.YoungsModulus <= 0 {
		return fmt.Errorf("Young's modulus must be positive, got %f", s.YoungsModulus)
	}
	if s.PoissonsRatio <= -1 || s.PoissonsRatio >= 0.5 {
		return fmt.Errorf("Poisson's ratio must be between -1 and 0.5, got %f", s.PoissonsRatio)
	}
	return nil
}

// BearingCapacityFactors returns Nc, Nq, and Ngamma using Meyerhof/Hansen formulas
func (s SoilParams) BearingCapacityFactors() (Nc, Nq, Ngamma float64) {
	phi := s.PhiPrime

	// Nq factor
	Nq = math.Exp(math.Pi*math.Tan(phi)) * math.Pow(math.Tan(math.Pi/4+phi/2), 2)

	// Nc factor
	Nc = (Nq - 1) * (1 / math.Tan(phi))
	if phi < 0.001 { // Handle φ = 0 case (undrained)
		Nc = 5.14
	}

	// Ngamma factor (Hansen)
	Ngamma = 1.5 * (Nq - 1) * math.Tan(phi)

	return Nc, Nq, Ngamma
}

func (s SoilParams) KActive() float64 {
	return (1.0 - math.Sin(s.PhiPrime)) / (1.0 + math.Sin(s.PhiPrime))
}

func (s SoilParams) KPassive() float64 {
	return 1 / s.KActive()
}

func (s SoilParams) K0() float64 {
	return 1 - math.Sin(s.PhiPrime)
}

func (s SoilParams) ShearModulus() float64 {
	return s.YoungsModulus / (2 * (1 + s.PoissonsRatio))
}

func (s SoilParams) BulkModulus() float64 {
	return s.YoungsModulus / (3 * (1 - 2*s.PoissonsRatio))
}
