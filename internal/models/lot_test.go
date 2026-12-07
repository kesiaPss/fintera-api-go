package models

import (
	"math"
	"testing"
)

func TestLotAreaUnitNative(t *testing.T) {
	vara2 := MeasurementUnitVara2
	lot := Lot{
		Length:          20,
		Width:           10,
		MeasurementUnit: &vara2,
	}
	if got := lot.Area(); math.Abs(got-286.2) > 0.001 {
		t.Errorf("20x10 m in vara2 = %v, want 286.2", got)
	}
	if got := lot.AreaM2(); got != 200 {
		t.Errorf("AreaM2 = %v, want 200", got)
	}
}

func TestLotAreaFT2(t *testing.T) {
	ft2 := MeasurementUnitFT2
	lot := Lot{
		Length:          20,
		Width:           10,
		MeasurementUnit: &ft2,
	}
	if got := lot.Area(); math.Abs(got-2152.78) > 0.001 {
		t.Errorf("20x10 m in ft2 = %v, want 2152.78", got)
	}
}

func TestLotAreaLegacyNilUnit(t *testing.T) {
	lot := Lot{Length: 20, Width: 10}
	if got := lot.Area(); got != 200 {
		t.Errorf("nil unit area = %v, want 200 (legacy m2 behavior)", got)
	}
	if got := lot.AreaM2(); got != 200 {
		t.Errorf("nil unit AreaM2 = %v, want 200", got)
	}
}

func TestLotAreaOverrideStaysInUnit(t *testing.T) {
	override := 300.0 // admin-entered area in the project unit
	vara2 := MeasurementUnitVara2
	lot := Lot{
		Length:          20,
		Width:           10,
		OverrideArea:    &override,
		MeasurementUnit: &vara2,
	}
	if got := lot.Area(); got != 300 {
		t.Errorf("override area = %v, want 300 (stored in the unit)", got)
	}
	want := ConvertArea(300, MeasurementUnitVara2, MeasurementUnitM2)
	if got := lot.AreaM2(); math.Abs(got-want) > 0.001 {
		t.Errorf("override AreaM2 = %v, want %v", got, want)
	}
}

func TestLotAreaUnknownUnitFallsBackToRaw(t *testing.T) {
	weird := "furlong2"
	lot := Lot{
		Length:          20,
		Width:           10,
		MeasurementUnit: &weird,
	}
	if got := lot.Area(); got != 200 {
		t.Errorf("unknown unit area = %v, want 200 (unchanged value)", got)
	}
}
