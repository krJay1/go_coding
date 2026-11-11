package main

import (
	"fmt"
	"regexp"
	"strings"
)

func main() {
	testStr := "Never odd or even."

	re := regexp.MustCompile(`[^a-zA-Z]*`)
	src := re.ReplaceAllLiteralString(testStr, "")
	fmt.Println(src)
	revSrc := ""
	for _, chr := range src {
		revSrc = string(chr) + revSrc
	}
	fmt.Println(revSrc)
	if strings.EqualFold(src, revSrc) {
		fmt.Println("Padindrom")
	} else {
		fmt.Println("Not Padindrom")
	}

}
