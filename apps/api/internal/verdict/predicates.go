package verdict

import (
	"spectr/apps/api/internal/normalize"
	"spectr/packages/rules"
)

type predicate func(f Facts, t rules.Thresholds) bool

var predicates = map[string]predicate{
	"matrix_exact":              func(f Facts, _ rules.Thresholds) bool { return f.MatrixMatch == normalize.MatchExact },
	"matrix_partial":            func(f Facts, _ rules.Thresholds) bool { return f.MatrixMatch == normalize.MatchPartial },
	"matrix_absent":             func(f Facts, _ rules.Thresholds) bool { return f.MatrixAbsent },
	"matrix_printed":            func(f Facts, _ rules.Thresholds) bool { return f.MatrixPrinted },
	"ean_match_matrix_mismatch": func(f Facts, _ rules.Thresholds) bool { return f.EANMatched && f.MatrixMatch == normalize.MatchNone },
	"ean_in_clone_list":         func(f Facts, _ rules.Thresholds) bool { return f.EANInCloneList },
	"ean_checksum_invalid":      func(f Facts, _ rules.Thresholds) bool { return f.EANProvided && f.EANChecksumInvalid },
	"mould_blacklisted":         func(f Facts, _ rules.Thresholds) bool { return f.MouldBlacklisted },
	"sid_plant_market_mismatch": func(f Facts, _ rules.Thresholds) bool {
		return f.PlantCountry != "" && f.MarketCountry != "" && f.PlantCountry != f.MarketCountry
	},
	"sid_present_before_era":       func(f Facts, t rules.Thresholds) bool { return f.SIDPresent && f.Year > 0 && f.Year < t.SIDEraYear },
	"sid_missing_after_era":        func(f Facts, t rules.Thresholds) bool { return !f.SIDPresent && f.Year >= t.SIDEraYear },
	"mastering_mould_incompatible": func(f Facts, _ rules.Thresholds) bool { return f.MasteringMouldIncompat },
	"dye_saturation_high":          func(f Facts, t rules.Thresholds) bool { return f.DyeSaturation > t.DyeSaturation },
	"bronze_or_rot":                func(f Facts, _ rules.Thresholds) bool { return f.BronzeOrRot },
	"license_multi_label":          func(f Facts, _ rules.Thresholds) bool { return f.LicenseMultiLabel },
	"license_confirmed":            func(f Facts, _ rules.Thresholds) bool { return f.LicenseConfirmed },
	"year_outside_plant_period":    func(f Facts, _ rules.Thresholds) bool { return f.YearOutsidePlantPeriod },

	"year_before_era_no_sid": func(f Facts, t rules.Thresholds) bool { return !f.SIDPresent && f.Year > 0 && f.Year < t.SIDEraYear },
	"legal_promo_cdr":        func(f Facts, _ rules.Thresholds) bool { return f.LegalPromoCDR },
	"audiophile_gold":        func(f Facts, _ rules.Thresholds) bool { return f.AudiophileGold },
	"plant_owner_changed":    func(f Facts, _ rules.Thresholds) bool { return f.PlantOwnerChanged },
}
