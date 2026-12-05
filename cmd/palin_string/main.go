package main

import (
	"fmt"
	"regexp"
	"strings"
)

func main() {
	// start := time.Now()
	testStr := "A man, a plan, a canal: Panama"
	i := 0
	j := len(testStr) - 1
	re := regexp.MustCompile(`[^a-zA-Z0-9]`)

	NotPalin := false

	for i < j {
		val1 := string(testStr[i])
		val2 := string(testStr[j])
		i++
		j--
		if re.MatchString(val1) {
			if j != len(testStr)-1 {
				j++
			}
			continue
		}
		if re.MatchString(val2) {
			if i != 0 {
				i--
			}
			continue
		}

		if !strings.EqualFold(val1, val2) {
			NotPalin = true
			break
		}
		NotPalin = false
	}
	fmt.Println("Is Palin - ", !NotPalin)
	// time.Sleep(2 * time.Second)
	// elapsed := time.Since(start)
	// fmt.Println(elapsed.Seconds())
}
