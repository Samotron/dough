package dough

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
)

type GroundModel struct {
	Reference        string       `json:"reference"`
	GroundwaterLevel float64      `json:"groundwater_level"`
	Layers           []SoilLayer  `json:"layers"`
	Materials        []SoilParams `json:"materials"`
	RigidBase        float64      `json:"rigid_base"`
}

type PressureType string

const (
	Active  PressureType = "active"
	Passive PressureType = "passive"
	AtRest  PressureType = "atrest"
)

func (g GroundModel) getMaxLevel() float64 {
	var max float64
	for _, x := range g.Layers {
		if x.TopLevel > max {
			max = x.TopLevel
		}
	}
	return max
}

func (g *GroundModel) sortLayers() {
	slices.SortFunc(g.Layers, func(a, b SoilLayer) int {
		return cmp.Compare(b.TopLevel, a.TopLevel)
	})
}

// GetLayerAtLevel returns the soil layer at the given level.
// Layers are assumed to be sorted with highest TopLevel first.
// Returns nil if no layer is found at the given level.
func (g GroundModel) GetLayerAtLevel(level float64) *SoilLayer {
	for i := range g.Layers {
		// Check if level is at or below this layer's top
		if level <= g.Layers[i].TopLevel {
			// Check if this is the last layer or if level is above the next layer's top
			if i == len(g.Layers)-1 || level > g.Layers[i+1].TopLevel {
				return &g.Layers[i]
			}
		}
	}
	return nil
}

// GetSoilParams returns the soil parameters for the given soil reference.
// Returns nil if no matching soil parameters are found.
func (g GroundModel) GetSoilParams(reference string) *SoilParams {
	for i := range g.Materials {
		if g.Materials[i].Reference == reference {
			return &g.Materials[i]
		}
	}
	return nil
}

// GetSoilParamsAtLevel returns the soil parameters at the given level.
// This combines GetLayerAtLevel and GetSoilParams.
// Returns nil if no layer is found at the level or if the layer's soil parameters don't exist.
func (g GroundModel) GetSoilParamsAtLevel(level float64) *SoilParams {
	layer := g.GetLayerAtLevel(level)
	if layer == nil {
		return nil
	}
	return g.GetSoilParams(layer.Reference)
}

func (g GroundModel) GetPWPAtLevel(level float64) float64 {
	if level > g.GroundwaterLevel {
		return 0.0
	}
	depth := math.Abs(level - g.GroundwaterLevel)
	return depth * 10.0
}

// GetTotalStressAtLevel calculates the total vertical stress at a given level
// by integrating the unit weight of soil layers from the surface down to the level.
// Returns 0 if the level is above the ground surface or if calculation fails.
func (g GroundModel) GetTotalStressAtLevel(level float64) float64 {
	groundSurface := g.getMaxLevel()

	// If level is above ground surface, return 0
	if level > groundSurface {
		return 0.0
	}

	totalStress := 0.0
	currentLevel := groundSurface

	// Iterate through layers from top to bottom
	for i := 0; i < len(g.Layers); i++ {
		layer := &g.Layers[i]

		// Get the soil parameters for this layer
		soilParams := g.GetSoilParams(layer.Reference)
		if soilParams == nil {
			continue // Skip if soil parameters not found
		}

		// Determine the bottom of the current calculation segment
		var bottomLevel float64
		if i < len(g.Layers)-1 {
			bottomLevel = g.Layers[i+1].TopLevel
		} else {
			// Last layer extends to rigid base
			bottomLevel = g.RigidBase
		}

		// If target level is in this layer
		if level <= currentLevel && level >= bottomLevel {
			// Calculate stress from currentLevel to target level
			thickness := currentLevel - level
			totalStress += thickness * soilParams.UnitWeight
			break
		}

		// If target level is below this layer
		if level < bottomLevel {
			// Calculate stress for entire layer thickness
			thickness := currentLevel - bottomLevel
			totalStress += thickness * soilParams.UnitWeight
			currentLevel = bottomLevel
		}
	}

	return totalStress
}

// GetEffectiveStressAtLevel calculates the effective vertical stress at a given level
// using the formula: σ' = σ - u (effective stress = total stress - pore water pressure)
func (g GroundModel) GetEffectiveStressAtLevel(level float64) float64 {
	totalStress := g.GetTotalStressAtLevel(level)
	pwp := g.GetPWPAtLevel(level)
	return totalStress - pwp
}

// EarthPressureAtLevel calculates the lateral earth pressure at a given level.
// pressureType: Active, Passive, or AtRest
// Returns the total horizontal stress (effective + pore water pressure)
func (g GroundModel) EarthPressureAtLevel(level float64, pressureType PressureType) float64 {
	soilParams := g.GetSoilParamsAtLevel(level)
	if soilParams == nil {
		return 0.0
	}

	effectiveVerticalStress := g.GetEffectiveStressAtLevel(level)
	var effectivePressure float64

	switch pressureType {
	case Active:
		Ka := soilParams.KActive()
		effectivePressure = Ka*effectiveVerticalStress - 2*soilParams.CPrime*math.Sqrt(Ka)
		// Active pressure cannot be negative (tension cutoff)
		if effectivePressure < 0 {
			effectivePressure = 0.0
		}
	case Passive:
		Kp := soilParams.KPassive()
		effectivePressure = Kp*effectiveVerticalStress + 2*soilParams.CPrime*math.Sqrt(Kp)
	case AtRest:
		K0 := soilParams.K0()
		effectivePressure = K0 * effectiveVerticalStress
	default:
		return 0.0
	}

	// Return total pressure (effective + pore water)
	pwp := g.GetPWPAtLevel(level)
	return effectivePressure + pwp
}

// EarthPressureResultant represents the resultant force and moment from earth pressure
type EarthPressureResultant struct {
	Force             float64 // Total horizontal force per unit width (kN/m or lb/ft)
	MomentAboutBase   float64 // Moment about the base level (kN·m/m or lb·ft/ft)
	CentroidAboveBase float64 // Height of resultant force above base level
	PressureAtTop     float64 // Pressure at top level
	PressureAtBase    float64 // Pressure at base level
}

// GetEarthPressure calculates the resultant earth pressure force and moment
// from the ground surface down to baseLevel using numerical integration.
// pressureType: Active, Passive, or AtRest
func (g GroundModel) GetEarthPressure(baseLevel float64, pressureType PressureType) EarthPressureResultant {
	topLevel := g.getMaxLevel()
	height := topLevel - baseLevel

	if height <= 0 {
		return EarthPressureResultant{}
	}

	// Sample every 0.1m, minimum 10 divisions
	divisions := int(height / 0.1)
	if divisions < 10 {
		divisions = 10
	}

	dz := height / float64(divisions-1)

	var totalForce float64
	var totalMoment float64

	// Trapezoidal rule integration
	for i := 0; i < divisions; i++ {
		z := baseLevel + float64(i)*dz
		pressure := g.EarthPressureAtLevel(z, pressureType)

		// Lever arm from base
		leverArm := z - baseLevel

		// Trapezoidal rule weights
		weight := 1.0
		if i == 0 || i == divisions-1 {
			weight = 0.5
		}

		totalForce += pressure * weight * dz
		totalMoment += pressure * leverArm * weight * dz
	}

	// Calculate centroid height above base
	var centroidAboveBase float64
	if totalForce > 0 {
		centroidAboveBase = totalMoment / totalForce
	}

	return EarthPressureResultant{
		Force:             totalForce,
		MomentAboutBase:   totalMoment,
		CentroidAboveBase: centroidAboveBase,
		PressureAtTop:     g.EarthPressureAtLevel(topLevel, pressureType),
		PressureAtBase:    g.EarthPressureAtLevel(baseLevel, pressureType),
	}
}

// GetEarthPressureWithSurcharge calculates earth pressure with a uniform surcharge load.
// surcharge: uniform surcharge pressure at the surface (kN/m² or psf)
func (g GroundModel) GetEarthPressureWithSurcharge(baseLevel float64, pressureType PressureType, surcharge float64) EarthPressureResultant {
	result := g.GetEarthPressure(baseLevel, pressureType)

	// Additional force from surcharge
	topLevel := g.getMaxLevel()
	height := topLevel - baseLevel

	// Get average K over the depth
	soilParamsTop := g.GetSoilParamsAtLevel(topLevel)
	soilParamsBase := g.GetSoilParamsAtLevel(baseLevel)

	var avgK float64
	if soilParamsTop != nil && soilParamsBase != nil {
		var kTop, kBase float64
		switch pressureType {
		case Active:
			kTop = soilParamsTop.KActive()
			kBase = soilParamsBase.KActive()
		case Passive:
			kTop = soilParamsTop.KPassive()
			kBase = soilParamsBase.KPassive()
		case AtRest:
			kTop = soilParamsTop.K0()
			kBase = soilParamsBase.K0()
		}
		avgK = (kTop + kBase) / 2.0
	} else if soilParamsTop != nil {
		switch pressureType {
		case Active:
			avgK = soilParamsTop.KActive()
		case Passive:
			avgK = soilParamsTop.KPassive()
		case AtRest:
			avgK = soilParamsTop.K0()
		}
	} else if soilParamsBase != nil {
		switch pressureType {
		case Active:
			avgK = soilParamsBase.KActive()
		case Passive:
			avgK = soilParamsBase.KPassive()
		case AtRest:
			avgK = soilParamsBase.K0()
		}
	} else {
		avgK = 0.5
	}

	// Surcharge creates uniform lateral pressure = K * q
	surchargeForce := avgK * surcharge * height
	surchargeMoment := surchargeForce * (height / 2.0)

	// Combine with existing earth pressure
	totalForce := result.Force + surchargeForce
	totalMoment := result.MomentAboutBase + surchargeMoment

	return EarthPressureResultant{
		Force:             totalForce,
		MomentAboutBase:   totalMoment,
		CentroidAboveBase: totalMoment / totalForce,
		PressureAtTop:     result.PressureAtTop + avgK*surcharge,
		PressureAtBase:    result.PressureAtBase + avgK*surcharge,
	}
}

// Excavate lowers the ground surface to the specified level by removing soil layers
// or adjusting the top layer. Layers above the new level are removed, and if the
// excavation level falls within a layer, that layer's TopLevel is adjusted.
// Returns the modified ground model.
func (g *GroundModel) Excavate(newLevel float64) {
	g.sortLayers()
	currentMax := g.getMaxLevel()

	// If new level is at or above current surface, no excavation needed
	if newLevel >= currentMax {
		return
	}

	// Remove all layers above the new level
	var remainingLayers []SoilLayer
	for _, layer := range g.Layers {
		// Determine the bottom of this layer
		bottomLevel := g.RigidBase
		for _, l := range g.Layers {
			if l.TopLevel < layer.TopLevel && l.TopLevel > bottomLevel {
				bottomLevel = l.TopLevel
			}
		}

		// Keep layers that have some portion below the new level
		if bottomLevel < newLevel {
			remainingLayers = append(remainingLayers, layer)
		}
	}

	g.Layers = remainingLayers

	// If excavation level is within the top layer, adjust its top level
	if len(g.Layers) > 0 {
		g.sortLayers()
		if g.Layers[0].TopLevel > newLevel {
			g.Layers[0].TopLevel = newLevel
		}
	}
}

// Fill raises the ground surface by adding a new soil layer at the specified level.
// The fill layer uses the provided material reference and extends from the current
// ground surface up to the new level. If newLevel is below the current surface,
// no fill is added.
func (g *GroundModel) Fill(newLevel float64, fillMaterialRef string) {
	g.sortLayers()
	currentMax := g.getMaxLevel()

	// If new level is at or below current surface, no fill needed
	if newLevel <= currentMax {
		return
	}

	// Create new fill layer
	fillLayer := SoilLayer{
		Name:      "Fill",
		Reference: fillMaterialRef,
		TopLevel:  newLevel,
	}

	// Add fill layer to the beginning (it will be the highest)
	g.Layers = append([]SoilLayer{fillLayer}, g.Layers...)
}

// ExcavateAndReplace removes soil down to the specified level and replaces it
// with a new fill material. This is useful for modeling soil replacement or
// ground improvement scenarios.
func (g *GroundModel) ExcavateAndReplace(excavationLevel float64, fillLevel float64, fillMaterialRef string) {
	g.Excavate(excavationLevel)
	g.Fill(fillLevel, fillMaterialRef)
}

// AddMaterial adds a new soil material to the ground model's Materials list.
// If a material with the same reference already exists, it returns an error.
func (g *GroundModel) AddMaterial(material SoilParams) error {
	// Check if material reference already exists
	if g.GetSoilParams(material.Reference) != nil {
		return fmt.Errorf("material with reference '%s' already exists", material.Reference)
	}

	// Validate the material parameters
	if err := material.Validate(); err != nil {
		return fmt.Errorf("invalid material parameters: %w", err)
	}

	g.Materials = append(g.Materials, material)
	return nil
}

// UpdateMaterial updates an existing soil material in the ground model.
// If the material reference doesn't exist, it returns an error.
func (g *GroundModel) UpdateMaterial(material SoilParams) error {
	// Validate the material parameters
	if err := material.Validate(); err != nil {
		return fmt.Errorf("invalid material parameters: %w", err)
	}

	// Find and update the material
	for i := range g.Materials {
		if g.Materials[i].Reference == material.Reference {
			g.Materials[i] = material
			return nil
		}
	}

	return fmt.Errorf("material with reference '%s' not found", material.Reference)
}

// RemoveMaterial removes a soil material from the ground model by reference.
// If the material is currently used by any layer, it returns an error.
func (g *GroundModel) RemoveMaterial(reference string) error {
	// Check if any layer uses this material
	for _, layer := range g.Layers {
		if layer.Reference == reference {
			return fmt.Errorf("cannot remove material '%s': used by layer '%s'", reference, layer.Name)
		}
	}

	// Find and remove the material
	for i := range g.Materials {
		if g.Materials[i].Reference == reference {
			g.Materials = append(g.Materials[:i], g.Materials[i+1:]...)
			return nil
		}
	}

	return fmt.Errorf("material with reference '%s' not found", reference)
}

// AddOrUpdateMaterial adds a new material or updates an existing one.
// This is a convenience function that combines AddMaterial and UpdateMaterial.
func (g *GroundModel) AddOrUpdateMaterial(material SoilParams) error {
	// Validate the material parameters
	if err := material.Validate(); err != nil {
		return fmt.Errorf("invalid material parameters: %w", err)
	}

	// Check if material exists
	for i := range g.Materials {
		if g.Materials[i].Reference == material.Reference {
			g.Materials[i] = material
			return nil
		}
	}

	// Material doesn't exist, add it
	g.Materials = append(g.Materials, material)
	return nil
}

// ListMaterials returns a slice of all material references in the ground model.
func (g GroundModel) ListMaterials() []string {
	refs := make([]string, len(g.Materials))
	for i, mat := range g.Materials {
		refs[i] = mat.Reference
	}
	return refs
}

// ToJSON returns the JSON string representation of the GroundModel.
func (g GroundModel) ToJSON() (string, error) {
	data, err := json.MarshalIndent(g, "", "  ")
	if err != nil {
		return "", fmt.Errorf("failed to marshal ground model to JSON: %w", err)
	}
	return string(data), nil
}

// FromJSON parses a JSON string and populates the GroundModel.
func (g *GroundModel) FromJSON(jsonStr string) error {
	if err := json.Unmarshal([]byte(jsonStr), g); err != nil {
		return fmt.Errorf("failed to unmarshal JSON to ground model: %w", err)
	}
	return nil
}

// SaveToFile writes the GroundModel to a JSON file.
func (g GroundModel) SaveToFile(filename string) error {
	data, err := json.MarshalIndent(g, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal ground model: %w", err)
	}

	if err := os.WriteFile(filename, data, 0644); err != nil {
		return fmt.Errorf("failed to write file %s: %w", filename, err)
	}

	return nil
}

// LoadFromFile reads a GroundModel from a JSON file.
func (g *GroundModel) LoadFromFile(filename string) error {
	data, err := os.ReadFile(filename)
	if err != nil {
		return fmt.Errorf("failed to read file %s: %w", filename, err)
	}

	if err := json.Unmarshal(data, g); err != nil {
		return fmt.Errorf("failed to unmarshal JSON from file %s: %w", filename, err)
	}

	return nil
}

// NewGroundModelFromFile creates a new GroundModel by loading from a JSON file.
// This is a convenience constructor.
func NewGroundModelFromFile(filename string) (*GroundModel, error) {
	g := &GroundModel{}
	if err := g.LoadFromFile(filename); err != nil {
		return nil, err
	}
	return g, nil
}

// NewGroundModelFromJSON creates a new GroundModel by parsing a JSON string.
// This is a convenience constructor.
func NewGroundModelFromJSON(jsonStr string) (*GroundModel, error) {
	g := &GroundModel{}
	if err := g.FromJSON(jsonStr); err != nil {
		return nil, err
	}
	return g, nil
}
