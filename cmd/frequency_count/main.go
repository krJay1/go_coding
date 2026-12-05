package main

import "fmt"

func main() {
	var test []int = []int{11, 1, 2, 44, 44, 5, 55, 2, 55, 99, 8, 44}
	var freq map[int]int = make(map[int]int, len(test))
	inital := 0
	var idx int
	for i := 0; i < len(test); i++ {
		count, ok := freq[test[i]]
		if ok {
			newCount := count + 1
			freq[test[i]] = newCount
			if newCount > inital {
				inital = newCount
				idx = test[i]
			}
		} else {
			freq[test[i]] = 1
		}
	}
	fmt.Println(freq)
	fmt.Println(idx, inital)
}
