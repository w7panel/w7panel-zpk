package formula

import (
	"testing"

	"github.com/w7panel/w7panel-zpk/common/accessor"
	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
)

func TestApplyBaseInfoAddsRootCAAnnotationForRegisteredSite(t *testing.T) {
	formula := Formula{
		Setting: &accessor.FormulaSettingOption{
			BaseInfo: &accessor.FormulaBaseInfoOption{
				RegisterSite: true,
			},
		},
	}
	manifest := &commonlogic.Manifest{}

	formula.ApplyBaseInfo(manifest)

	if got := manifest.Application.Annotation[rootCAInjectionAnnotationKey]; got != rootCAInjectionAnnotationValue {
		t.Fatalf("annotation %s = %#v, want %q", rootCAInjectionAnnotationKey, got, rootCAInjectionAnnotationValue)
	}
}

func TestApplyBaseInfoRemovesRootCAAnnotationWhenSiteRegistrationDisabled(t *testing.T) {
	formula := Formula{
		Setting: &accessor.FormulaSettingOption{
			BaseInfo: &accessor.FormulaBaseInfoOption{
				Annotation: map[string]interface{}{
					rootCAInjectionAnnotationKey: "true",
					"example.com/keep":           "value",
				},
			},
		},
	}
	manifest := &commonlogic.Manifest{}

	formula.ApplyBaseInfo(manifest)

	if _, exists := manifest.Application.Annotation[rootCAInjectionAnnotationKey]; exists {
		t.Fatalf("annotation %s should be removed", rootCAInjectionAnnotationKey)
	}
	if got := manifest.Application.Annotation["example.com/keep"]; got != "value" {
		t.Fatalf("unrelated annotation = %#v, want %q", got, "value")
	}
}

func TestGetBaseInfoNormalizesLegacyRegisteredSiteManifest(t *testing.T) {
	manifest := &commonlogic.Manifest{
		Application: commonlogic.Application{
			RegisterSite: true,
		},
	}
	formula := Formula{Manifest: manifest}

	baseInfo := formula.GetBaseInfo()

	if got := baseInfo.Annotation[rootCAInjectionAnnotationKey]; got != rootCAInjectionAnnotationValue {
		t.Fatalf("legacy annotation %s = %#v, want %q", rootCAInjectionAnnotationKey, got, rootCAInjectionAnnotationValue)
	}
}
