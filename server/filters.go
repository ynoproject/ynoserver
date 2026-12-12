package server

import (
	"bufio"
	"os"
	"regexp"
	"strings"
)

var (
	wordFilter *regexp.Regexp
	nameFilter *regexp.Regexp
)

func initFilters() {
	var filter, err = loadFilter("filterwords.txt")
	if err == nil {
		wordFilter = filter
	}

	filter, err = loadFilter("filternames.txt")
	if err == nil {
		nameFilter = filter
	}
}

func loadFilter(path string) (*regexp.Regexp, error) {
	data, err := os.Open(path)
	if err != nil {
		return nil, err
	}

	scanner := bufio.NewScanner(data)
	return compileFilter(scanner)
}

func compileFilter(scanner *bufio.Scanner) (*regexp.Regexp, error) {
	var regexStr strings.Builder
	regexStr.WriteString("(?i)(")

	var wordAdded bool
	for scanner.Scan() {
		if wordAdded {
			regexStr.WriteString("|")
		}

		regexStr.WriteString(scanner.Text())

		wordAdded = true
	}

	return regexp.Compile(regexStr.String() + ")")
}
