package dough

type SoilLayer struct {
	Name      string  `json:"name"`
	Reference string  `json:"reference"`
	TopLevel  float64 `json:"top_level"`
}

func (s *SoilLayer) UpdateTopLevel(newLevel float64) {
	s.TopLevel = newLevel
}

func (s *SoilLayer) UpdateMaterialReference(newRef string) {
	s.Reference = newRef
}
