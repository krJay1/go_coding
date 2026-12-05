package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"
)

func main() {
	rdb := redis.NewClient(&redis.Options{
		Addr:     "localhost:6379",
		Password: "",
		DB:       0,
	})
	defer rdb.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	timeoutCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if err := rdb.Ping(timeoutCtx).Err(); err != nil {
		log.Fatalf("Could not connect to Redis: %v", err)
	}

	err := rdb.Set(timeoutCtx, "session:user_101", "active_token_xyz", 10*time.Minute).Err()
	if err != nil {
		log.Fatal(err)
	}

	token, err := rdb.Get(timeoutCtx, "session:user_101").Result()
	if err == redis.Nil {
		fmt.Println("Key does not exist")
	} else if err != nil {
		log.Fatal(err)
	} else {
		fmt.Println("Session Token:", token)
	}

	<-ctx.Done()

	fmt.Println("Shutting down gracefully")

}
