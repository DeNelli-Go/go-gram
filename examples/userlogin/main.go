// User login: signs in with a phone number and sends "hello" to Saved Messages.
//
//	export GOGRAM_API_ID=123456 GOGRAM_API_HASH=abcdef... GOGRAM_PHONE=+911234567890
//	go run ./examples/userlogin
package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"

	gogram "github.com/shamilhabeebnelli/go-gram"
)

func ask(prompt string) (string, error) {
	fmt.Print(prompt)
	s, err := bufio.NewReader(os.Stdin).ReadString('\n')
	return strings.TrimSpace(s), err
}

func main() {
	id, _ := strconv.Atoi(os.Getenv("GOGRAM_API_ID"))
	c := gogram.NewClient(gogram.Config{APIID: id, APIHash: os.Getenv("GOGRAM_API_HASH"), SessionFile: "user.session"})
	ctx := context.Background()
	err := c.LoginUser(ctx, os.Getenv("GOGRAM_PHONE"),
		func() (string, error) { return ask("Login code: ") },
		func() (string, error) { return ask("2FA password: ") })
	if err != nil {
		log.Fatal(err)
	}
	me, err := c.GetMe(ctx)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("signed in as", me.Str("first_name"))
	if _, err := c.SendMessage(ctx, "me", "hello from Go-Gram"); err != nil {
		log.Fatal(err)
	}
	fmt.Println("sent to Saved Messages")
}
