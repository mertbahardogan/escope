package tui

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/mertbahardogan/escope/internal/calculator"
	"github.com/mertbahardogan/escope/internal/calculatorsession"
	"github.com/mertbahardogan/escope/internal/connection"
	"github.com/mertbahardogan/escope/internal/constants"
)

func TestCalculatorInputAndSnapshot(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	connection.SetConfig(connection.Config{Host: "http://localhost:9200"})
	t.Cleanup(connection.ClearConfig)
	m := NewCalculatorModel(nil, true, &CalculatorHeader{HostAlias: "catalog", Status: constants.HealthYellow})
	if m.Init() != nil || !strings.Contains(m.View(), "Cluster: catalog") {
		t.Fatal(m.View())
	}
	key := func(k tea.KeyType) tea.Cmd {
		_, cmd := m.Update(tea.KeyMsg{Type: k})
		return cmd
	}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 9})
	key(tea.KeyBackspace)
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(".")})
	key(tea.KeyCtrlS)
	if !strings.Contains(m.View(), "Save failed") {
		t.Fatal("invalid input saved")
	}
	key(tea.KeyBackspace)
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("6x")})
	if m.fields[0] != "6" || m.saveHint != "" {
		t.Fatal(m.fields, m.saveHint)
	}
	key(tea.KeyShiftTab)
	key(tea.KeyLeft)
	if m.focus != calculator.IncludesVectorsField || m.fields[m.focus] != "1" || m.scroll == 0 {
		t.Fatal("failed to wrap and edit size option")
	}
	key(tea.KeyTab)
	if m.focus != 0 || m.scroll != 0 {
		t.Fatal("wrap did not restore first page")
	}
	for range calculator.QuantizationField {
		key(tea.KeyDown)
	}
	key(tea.KeyRight)
	key(tea.KeyBackspace)
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("8")})
	if m.fields[m.focus] != strconv.Itoa(calculator.Int4Bits) {
		t.Fatal(m.fields)
	}
	key(tea.KeyCtrlS)
	if !strings.Contains(m.View(), constants.CalculatorMsgSaved) {
		t.Fatal(m.View())
	}
	restored := NewCalculatorModel(nil, true, nil)
	if !slices.Equal(restored.fields, m.fields) || restored.focus != m.focus || restored.scroll != m.scroll {
		t.Fatalf("snapshot did not round trip: %+v", restored)
	}
	key(tea.KeyHome)
	key(tea.KeyPgDown)
	if m.scroll == 0 {
		t.Fatal("page down did not scroll")
	}
	key(tea.KeyPgUp)
	if m.scroll != 0 {
		t.Fatal("page up did not return to start")
	}
	key(tea.KeyEnd)
	if m.scroll != m.maxScroll(m.lineCount()) || strings.Count(m.View(), "\n") != m.height-1 {
		t.Fatal(m.View())
	}
	m.Update(tea.WindowSizeMsg{Height: m.lineCount() + 2, Width: 100})
	if m.scroll != 0 || !strings.Contains(m.View(), "lines visible") {
		t.Fatal("resize did not clamp scroll")
	}
	if key(tea.KeyEsc) == nil {
		t.Fatal("escape did not quit")
	}
	if err := calculatorsession.Clear(); err != nil {
		t.Fatal(err)
	}
	if err := RunCalculatorTUI(nil, true, nil); err == nil {
		t.Fatal("opened missing snapshot")
	}
}

func TestCalculatorProjectionWarnings(t *testing.T) {
	input, msg := calculator.ParseFields(calculator.DefaultFields())
	if msg != "" {
		t.Fatal(msg)
	}
	input.Dimensions = 768
	input.Documents = 1000
	input.IncludesVectors = true
	for _, tc := range []struct {
		size float64
		want string
	}{
		{6, "undersized shards"}, {33, "relatively small shards"}, {90, "Good!"}, {300, "oversize-shard risk"},
	} {
		input.GBSize = tc.size
		m := NewCalculatorModel(&input, false, nil)
		content := m.renderFullContent()
		for _, want := range []string{tc.want, "RAM breakdown", "Page cache budget", "768", "HNSW"} {
			if !strings.Contains(content, want) {
				t.Errorf("missing %q for %.0f GiB", want, tc.size)
			}
		}
	}
	input.DataNodes = 1
	input.RAMGiBPerDataNode = 2
	if text := NewCalculatorModel(&input, false, nil).renderFullContent(); !strings.Contains(text, "replica placement") {
		t.Fatal("missing placement warning")
	}
}
