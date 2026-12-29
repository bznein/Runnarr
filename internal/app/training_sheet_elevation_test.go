package app

import (
	"math"
	"strings"
	"testing"
)

func TestTrainingSheetElevationOnlyForMarkedDays(t *testing.T) {
	values := [][]string{
		{"", "Mon", "Tues", "Wed", "Thurs", "Fri", "Sat", "Sun", "Total"},
		{"PLAN", "Easy", "Easy", "Tempo", "Easy", "Hills", "Easy", "Long run"},
		{"Distance"}, {"Time"}, {"Avg Pace"}, {"Avg HR"}, {"HR MAX"}, {"RPE"},
		{" elevation ", "", "Elevation gain", "", "Elevation:", "", " ELEVATION : "},
		{"Tuesday: check elevation", "", "Elevation:"},
	}
	grid := trainingSheetPreviewGridFromValues(values)
	for _, test := range []struct {
		cell, target string
	}{
		{"B2", "B9"}, {"C2", ""}, {"D2", ""}, {"E2", ""}, {"F2", "F9"},
		{"G2", ""}, {"H2", "H9"}, {"I2", ""}, {"F3", ""}, {"", ""},
	} {
		t.Run(test.cell, func(t *testing.T) {
			planned := PlannedActivity{SheetTitle: "W/E 03-01", PlanCell: test.cell}
			activity := Activity{DistanceM: 12340, ElevationGainM: 234.6}
			field := grid.elevationForPlan(planned.PlanCell, activity.ElevationGainM)
			plan, err := trainingSheetPreviewUpdatePlanForActivity(planned, activity, field, nil)
			if err != nil {
				t.Fatal(err)
			}
			updates, _ := writebackUpdatesForSection(plan.Updates, "summary")
			if len(plan.Warnings) != 0 || len(updates) != 1 && test.target == "" {
				t.Fatalf("unexpected summary changes or warnings: %+v", plan)
			}
			if test.target != "" && (len(updates) != 2 || updateValue(updates, "'W/E 03-01'!"+test.target) != float64(235)) {
				t.Fatalf("summary updates = %+v, want numeric 235 in %s", updates, test.target)
			}
		})
	}
}

func TestTrainingSheetElevationLivePreviewAndOverrides(t *testing.T) {
	planned := PlannedActivity{ID: "plan", SheetTitle: "WE 03-01", PlanCell: "F2"}
	activity := Activity{ID: "run", DistanceM: 10000, ElevationGainM: 234.6}
	region := trainingSheetPreviewRegion(planned)
	preview := func(label, current string, overrides map[string]string) TrainingSheetWritebackPreview {
		t.Helper()
		grid := trainingSheetPreviewGridFromGoogle(region, googleSheetPreviewResponseSheet{
			Data: []googleGridData{{StartRow: 8, StartColumn: 4, RowData: []googleRowData{
				{Values: []googleGridCell{{FormattedValue: label}, {FormattedValue: current}}},
			}}},
		})
		result, err := buildTrainingSheetPreview(planned, activity, overrides, grid, region, true)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}

	blank := preview("Elevation:", "", nil)
	if blank.WriteCount != 2 || blank.Grid.EndRow != 9 || len(blank.Warnings) != 0 {
		t.Fatalf("expected distance and elevation with row 9 visible, got %+v", blank.Changes)
	}
	cell := blank.Grid.Rows[8].Cells[5]
	if cell.Ref != "F9" || cell.Section != "summary" || cell.Label != "Elevation (m)" || cell.DisplayValue != "235" || cell.Status != "write" {
		t.Fatalf("F9 = %+v", cell)
	}
	conflict := preview("Elevation:", "210", nil)
	if conflict.Fingerprint == blank.Fingerprint || conflict.ConflictCount != 1 || conflict.Grid.Rows[8].Cells[5].Status != "conflict" {
		t.Fatalf("existing elevation did not invalidate preview and create a conflict: %+v", conflict.Changes)
	}
	manual := preview("Elevation:", "210", map[string]string{"F9": "220"})
	if cell := manual.Grid.Rows[8].Cells[5]; cell.Status != "manual" || cell.ProposedValue != "220" || manual.ConflictCount != 0 {
		t.Fatalf("edited elevation = %+v", cell)
	}
	// A stale import must never enable a write once the live label disappears.
	planned.Raw = map[string]any{"values": [][]string{nil, nil, nil, nil, nil, nil, nil, nil, {"", "", "", "", "Elevation:"}}}
	unmarked := preview("", "", nil)
	if unmarked.Fingerprint == blank.Fingerprint || unmarked.Grid.EndRow != 8 || len(unmarked.Changes) != 1 {
		t.Fatalf("removed label still proposed elevation: %+v", unmarked.Changes)
	}
}

func TestTrainingSheetElevationMissingOnlyWarnsForEmptyMarkedCell(t *testing.T) {
	planned := PlannedActivity{SheetTitle: "W/E 03-01", PlanCell: "F2"}
	values := make([][]string, 9)
	values[8] = []string{"", "", "", "", "Elevation:"}
	grid := trainingSheetPreviewGridFromValues(values)
	for _, gain := range []float64{0, -1, 0.3, math.NaN(), math.Inf(1)} {
		activity := Activity{DistanceM: 10000, ElevationGainM: gain}
		result, err := buildTrainingSheetPreview(planned, activity, nil, grid, trainingSheetPreviewRegion(planned), false)
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Warnings) != 2 || !strings.Contains(result.Warnings[0], "F9") || result.WriteCount != 1 || result.Changes[0].Label != "Distance" {
			t.Fatalf("gain %v, changes = %+v, warnings = %v", gain, result.Changes, result.Warnings)
		}
		if cell := result.Grid.Rows[8].Cells[5]; cell.Section != "" || cell.DisplayValue != "" {
			t.Fatalf("missing elevation was editable or populated: %+v", cell)
		}
	}
	if _, err := buildTrainingSheetPreview(planned, Activity{}, map[string]string{"F9": "80"}, grid, trainingSheetPreviewRegion(planned), true); err == nil {
		t.Fatal("accepted an override for missing elevation")
	}
	values[8] = append(values[8], "0")
	if field := trainingSheetPreviewGridFromValues(values).elevationForPlan("F2", 0); field.missing || field.metres != 0 {
		t.Fatalf("existing value should be left alone: %+v", field)
	}
	if field := grid.elevationForPlan("D2", 0); field.missing {
		t.Fatal("unmarked day produced a warning")
	}
}

func TestTrainingSheetElevationSavedOverrideRequiresLiveProposal(t *testing.T) {
	values := make([][]string, 9)
	values[8] = []string{"", "", "", "", "Elevation:", "210"}
	grid := trainingSheetPreviewGridFromValues(values)
	planned := PlannedActivity{SheetTitle: "Week", PlanCell: "F2"}
	activity := Activity{ElevationGainM: 235, RPE: intPointer(6)}
	overrides := map[string]string{"$f$9": "220", "F8": "7"}
	field := grid.elevationForPlan(planned.PlanCell, activity.ElevationGainM)
	field.discardInactiveOverride(overrides)
	plan, err := trainingSheetPreviewUpdatePlanForActivity(planned, activity, field, overrides)
	if err != nil {
		t.Fatal(err)
	}
	updates, manual := writebackUpdatesForSection(plan.Updates, "summary")
	if !manual["'Week'!F9"] || updateValue(updates, "'Week'!F9") != "220" {
		t.Fatalf("saved elevation override was lost: %+v", updates)
	}

	// Both a retry on an unmarked tab and a reflection-only save have no
	// elevation proposal. Other saved edits must still apply.
	field = trainingSheetPreviewGrid{}.elevationForPlan(planned.PlanCell, activity.ElevationGainM)
	field.discardInactiveOverride(overrides)
	plan, err = trainingSheetPreviewUpdatePlanForActivity(planned, activity, field, overrides)
	if err != nil {
		t.Fatal(err)
	}
	updates, _ = writebackUpdatesForSection(plan.Updates, "summary")
	reflection := reflectionWritebackUpdates(plan.Updates)
	if updateValue(updates, "'Week'!F9") != nil || len(reflection) != 1 || updateValue(reflection, "'Week'!F8") != "7" {
		t.Fatalf("unexpected retry or reflection updates: %+v / %+v", updates, reflection)
	}
}
