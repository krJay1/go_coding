package main

import (
	"fmt"
	"time"
)

func main() {
	var intArr []int = []int{11, 2, 3, 44, 2, 2, 2, 2, 2, 2, 2, 2}
	start := time.Now()
	// item := majorityElment(intArr)
	// if item == 0 {
	// 	fmt.Println("No majority element")
	// } else {
	// 	str := fmt.Sprintf("Majority element is: %d", item)
	// 	fmt.Println(str)
	// }
	item, winner := BoyerMooreMajority(intArr)
	if winner {
		fmt.Println("Winner is :", item)
	} else {
		fmt.Println("No majority element")
	}
	elapsed := time.Since(start)
	fmt.Println(elapsed.Seconds())
}

// func majorityElment(intArr []int) int {
// 	lenarr := len(intArr)

// 	limit := math.Floor(float64(lenarr) / 2)

// 	for i := 0; i < lenarr; i++ {
// 		count := 0
// 		for j := 0; j < lenarr; j++ {
// 			if intArr[j] == intArr[i] {
// 				count++
// 			}
// 		}
// 		if count > int(limit) {
// 			return intArr[i]
// 		}
// 	}
// 	return 0

// }

func BoyerMooreMajority(intarr []int) (int, bool) {

	candidate, count := 0, 0

	for _, n := range intarr {
		if count == 0 {
			candidate = n
		}

		if candidate == n {
			count++
		} else {
			count--
		}

	}

	count = 0
	fmt.Println(candidate)
	for _, j := range intarr {
		if j == candidate {
			count++
		}
	}
	fmt.Println(count)
	fmt.Println(len(intarr) / 2)
	if count > len(intarr)/2 {
		return candidate, true

	}
	return 0, false

}
