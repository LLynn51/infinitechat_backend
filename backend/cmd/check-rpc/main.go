package main

import (
	"backend/common/runtimeconfig"
	"backend/service/user/rpc/user"
	"context"
	"encoding/json"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"log"
	"os"
	"time"
)

func main() {
	runtimeconfig.MustLoadSecrets()
	address := os.Getenv("RPC_ADDR")
	if address == "" {
		address = "127.0.0.1:8105"
	}
	secret := os.Getenv("RPC_SECRET")
	if len(secret) < 32 {
		log.Fatal("RPC_SECRET is required")
	}
	connection, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatal(err)
	}
	defer connection.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ctx = metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+secret)
	response, err := user.NewUserRpcClient(connection).Health(ctx, &user.HealthRequest{})
	if err != nil {
		log.Fatal(err)
	}
	if response.Status != "ok" {
		log.Fatal("RPC is not healthy")
	}
	json.NewEncoder(os.Stdout).Encode(map[string]string{"service": response.Service, "status": response.Status})
}
