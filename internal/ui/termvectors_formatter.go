package ui

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/mertbahardogan/escope/internal/interfaces"
	"github.com/mertbahardogan/escope/internal/models"
)

const termDisplayWidth = 28

type TermvectorsFormatter struct{}

func NewTermvectorsFormatter() interfaces.TermvectorsFormatter {
	return &TermvectorsFormatter{}
}

func (f *TermvectorsFormatter) FormatTermvectorsTable(termInfos []models.TermInfo) string {
	if len(termInfos) == 0 {
		return "No term vectors found\n"
	}

	fieldGroups := make(map[string][]models.TermInfo)
	for _, termInfo := range termInfos {
		fieldGroups[termInfo.Field] = append(fieldGroups[termInfo.Field], termInfo)
	}

	var output strings.Builder
	var fields []string
	for field := range fieldGroups {
		fields = append(fields, field)
	}
	sort.Strings(fields)

	for _, fieldName := range fields {
		terms := fieldGroups[fieldName]

		sort.Slice(terms, func(i, j int) bool {
			if terms[i].TermFreq == terms[j].TermFreq {
				return terms[i].Term < terms[j].Term
			}
			return terms[i].TermFreq > terms[j].TermFreq
		})

		fmt.Fprintf(&output, "\nField: %s (%d terms)\n", fieldName, len(terms))

		headers := []string{"Term", "Frequency"}
		rows := make([][]string, 0, len(terms))

		for _, term := range terms {
			displayTerm := term.Term
			if chars := []rune(displayTerm); len(chars) > termDisplayWidth {
				displayTerm = string(chars[:termDisplayWidth-1]) + "…"
			}

			row := []string{
				displayTerm,
				fmt.Sprintf("%d", term.TermFreq),
			}
			rows = append(rows, row)
		}

		formatter := NewGenericTableFormatter()
		output.WriteString(formatter.FormatTable(headers, rows))
	}

	return output.String()
}

func (f *TermvectorsFormatter) FormatTermSearchResult(termInfos []models.TermInfo, searchTerm string) string {
	var rows [][]string
	for _, term := range termInfos {
		if term.Term == searchTerm {
			rows = append(rows, []string{term.Field, strconv.Itoa(term.TermFreq)})
		}
	}
	if len(rows) == 0 {
		return "\nSEARCH TERM NOT FOUND!\n\n"
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i][0] < rows[j][0] })
	return fmt.Sprintf("\nSEARCH TERM FOUND!\n\nTerm: %s\n", searchTerm) + NewGenericTableFormatter().FormatTable([]string{"Field", "Frequency"}, rows)
}

func (f *TermvectorsFormatter) FormatSummary(termInfos []models.TermInfo) string {
	if len(termInfos) == 0 {
		return "No term vectors to summarize\n"
	}

	fieldGroups := make(map[string][]models.TermInfo)
	totalTerms := 0
	maxFreq := 0

	for _, termInfo := range termInfos {
		fieldGroups[termInfo.Field] = append(fieldGroups[termInfo.Field], termInfo)
		totalTerms++
		if termInfo.TermFreq > maxFreq {
			maxFreq = termInfo.TermFreq
		}
	}

	var output strings.Builder

	output.WriteString("\nTERM VECTORS SUMMARY\n")
	output.WriteString("─────────────────────\n")
	fmt.Fprintf(&output, "Total Terms: %d\n", totalTerms)
	fmt.Fprintf(&output, "Fields Analyzed: %d\n", len(fieldGroups))
	fmt.Fprintf(&output, "Highest Frequency: %d\n\n", maxFreq)

	output.WriteString("FIELD BREAKDOWN\n")
	output.WriteString("────────────────\n")
	for _, fieldName := range slices.Sorted(maps.Keys(fieldGroups)) {
		terms := fieldGroups[fieldName]
		fmt.Fprintf(&output, "   • %s: %d terms\n", fieldName, len(terms))
	}
	output.WriteString("\n")
	return output.String()
}
