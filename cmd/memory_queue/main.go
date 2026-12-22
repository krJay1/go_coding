package main

import (
	"context"
	"fmt"
	"sync"
	"time"
)

type Job struct {
	ID      int
	Payload string
}

type Result struct {
	JobID int
	Err   error
}

func worker(
	ctx context.Context,
	id int,
	jobs <-chan Job,
	results chan<- Result,
	wg *sync.WaitGroup,
) {
	defer wg.Done()

	for {
		select {
		case <-ctx.Done():
			return
		case job, ok := <-jobs:
			if !ok {
				return
			}
			err := processJob(ctx, id, job)
			select {
			case results <- Result{JobID: job.ID, Err: err}:
			case <-ctx.Done():
				return
			}
		}

	}
}

func processJob(ctx context.Context, workerID int, job Job) error {
	select {
	case <-time.After(150 * time.Millisecond):
		fmt.Printf("worker %d finished job %d (%s)\n", workerID, job.ID, job.Payload)
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}

}

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	const numWorkers = 3
	const queueCapacity = 20

	jobs := make(chan Job, queueCapacity)
	results := make(chan Result, queueCapacity)

	var wg sync.WaitGroup
	for i := 1; i <= numWorkers; i++ {
		wg.Add(1)
		go worker(ctx, i, jobs, results, &wg)
	}

	// Producer: enqueue jobs
	go func() {
		defer close(jobs)
		for i := 1; i <= 10; i++ {
			job := Job{ID: i, Payload: fmt.Sprintf("task-%d", i)}
			select {
			case jobs <- job:
			case <-ctx.Done():
				return
			}
		}
	}()

	go func() {
		wg.Wait()
		close(results)
	}()

	for res := range results {
		if res.Err != nil {
			fmt.Printf("job %d failed: %v\n", res.JobID, res.Err)
		}
	}

}
