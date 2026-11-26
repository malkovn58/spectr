package verdict

import "spectr/apps/api/internal/normalize"

type Facts struct {
	Matrix        string
	MatrixMatch   normalize.MatchKind
	MatrixAbsent  bool
	MatrixPrinted bool

	EANProvided        bool
	EANChecksumInvalid bool
	EANMatched         bool
	EANInCloneList     bool

	CatNoMatched bool
	SIDMatches   int

	Year                   int
	SIDPresent             bool
	MouldBlacklisted       bool
	Plant                  string
	PlantCountry           string
	MarketCountry          string
	MasteringMouldIncompat bool
	YearOutsidePlantPeriod bool

	DyeSaturation float64
	BronzeOrRot   bool

	LicenseMultiLabel bool
	LicenseConfirmed  bool

	LegalPromoCDR     bool
	AudiophileGold    bool
	PlantOwnerChanged bool
}
