// Command agetool stands in for age-keygen and age -d in scripts/rehearsal.sh, using the age
// version Podsync itself is built with, so the rehearsal needs no separately installed age.
//
//	agetool keygen IDENTITY_FILE    write a new X25519 identity and print its public recipient
//	agetool decrypt IDENTITY_FILE   decrypt standard input to standard output
package main

import (
	"fmt"
	"io"
	"os"

	"filippo.io/age"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "agetool:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("usage: agetool keygen|decrypt IDENTITY_FILE")
	}
	switch args[0] {
	case "keygen":
		identity, err := age.GenerateX25519Identity()
		if err != nil {
			return err
		}
		text := fmt.Sprintf("# public key: %s\n%s\n", identity.Recipient(), identity)
		if err := os.WriteFile(args[1], []byte(text), 0600); err != nil {
			return err
		}
		fmt.Println(identity.Recipient())
		return nil
	case "decrypt":
		file, err := os.Open(args[1])
		if err != nil {
			return err
		}
		defer file.Close()
		identities, err := age.ParseIdentities(file)
		if err != nil {
			return err
		}
		plain, err := age.Decrypt(os.Stdin, identities...)
		if err != nil {
			return err
		}
		_, err = io.Copy(os.Stdout, plain)
		return err
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}
