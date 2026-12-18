// Command apitoken makes the key pairs of the issuers of tokens, and signs
// tokens, for the local system and for the checks that call an API without
// the frontend (TPL-0030). tools/scripts/stack.sh and
// tools/scripts/api-fuzz.sh run it; no service does.
//
//	apitoken keys -dir DIR ISSUER...
//	    For each issuer without keys in DIR, write DIR/ISSUER.pem, the
//	    private key in PKCS#8, which only its owner reads, and
//	    DIR/ISSUER.pub.pem, the public key. Keys that exist stay.
//	apitoken sign -key FILE -issuer NAME -audience CONTEXT
//	    [-person ID -email ADDRESS [-roles A,B]] [-lifetime DURATION]
//	    Print a token for the API of CONTEXT, signed with the private key in
//	    FILE as the issuer NAME: of the person ID, with the email address
//	    ADDRESS and the roles, if -person is given, else of the process of
//	    the issuer. It ends after DURATION, a minute unless given.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitoken"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

const usage = "usage: apitoken keys -dir DIR ISSUER...\n" +
	"       apitoken sign -key FILE -issuer NAME -audience CONTEXT [-person ID -email ADDRESS [-roles A,B]] [-lifetime DURATION]"

// run runs the command with the arguments after its name, and returns the
// exit code.
func run(args []string, stdout, stderr io.Writer) int {
	var err error
	switch {
	case len(args) > 0 && args[0] == "keys":
		err = keys(args[1:], stderr)
	case len(args) > 0 && args[0] == "sign":
		err = sign(args[1:], stdout, stderr)
	default:
		_, _ = fmt.Fprintln(stderr, usage)
		return 2
	}
	var wrong usageError
	if errors.As(err, &wrong) {
		// The flag package has said what is wrong already.
		if !errors.Is(err, errFlags) {
			_, _ = fmt.Fprintf(stderr, "apitoken: %v\n%s\n", err, usage)
		}
		return 2
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "apitoken: %v\n", err)
		return 1
	}
	return 0
}

// usageError is an error in the arguments, for which the command exits with 2.
type usageError struct{ error }

func (e usageError) Unwrap() error { return e.error }

// errFlags stands for an error of the flag package, which prints it itself.
var errFlags = errors.New("the flags are wrong")

func keys(args []string, stderr io.Writer) error {
	flags := flag.NewFlagSet("keys", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("dir", "", "the directory of the keys")
	if err := flags.Parse(args); err != nil {
		return usageError{errFlags}
	}
	if *dir == "" || flags.NArg() == 0 {
		return usageError{errors.New("keys needs -dir and at least one issuer")}
	}
	if err := os.MkdirAll(*dir, 0o700); err != nil {
		return err
	}
	for _, issuer := range flags.Args() {
		if err := keyPair(*dir, issuer); err != nil {
			return err
		}
	}
	return nil
}

// keyPair writes the key pair of the issuer to dir unless it is there.
func keyPair(dir, issuer string) error {
	key, err := apitoken.NewKey()
	if err != nil {
		return err
	}
	// The name is one that can sign, and no path.
	if _, err := apitoken.NewSigner(issuer, key); err != nil {
		return err
	}
	private := filepath.Join(dir, issuer+".pem")
	public := filepath.Join(dir, issuer+".pub.pem")
	hasPrivate, err := exists(private)
	if err != nil {
		return err
	}
	hasPublic, err := exists(public)
	if err != nil {
		return err
	}
	if hasPrivate && hasPublic {
		return nil
	}
	if hasPrivate || hasPublic {
		return fmt.Errorf("%s holds one key of the pair of %s alone; remove %s and %s, and run the command again", dir, issuer, private, public)
	}
	privatePEM, err := apitoken.MarshalPrivateKey(key)
	if err != nil {
		return err
	}
	publicPEM, err := apitoken.MarshalPublicKey(&key.PublicKey)
	if err != nil {
		return err
	}
	// The public key last: a pair is whole when both files are there.
	if err := write(private, privatePEM, 0o600); err != nil {
		return err
	}
	return write(public, publicPEM, 0o644)
}

func exists(path string) (bool, error) {
	_, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// write writes the file whole or not at all, with the permissions perm.
func write(path, text string, perm fs.FileMode) error {
	file, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	if _, err := file.WriteString(text); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Chmod(perm); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func sign(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("sign", flag.ContinueOnError)
	flags.SetOutput(stderr)
	keyFile := flags.String("key", "", "the file of the private key of the issuer, in PKCS#8")
	issuer := flags.String("issuer", "", "the name of the issuer, such as web")
	audience := flags.String("audience", "", "the context whose API the token is for")
	person := flags.String("person", "", "the id of the person; without it, the token is of the process of the issuer")
	email := flags.String("email", "", "the email address of the person, which a token of a person needs")
	roles := flags.String("roles", "", "the roles of the person, separated by commas")
	lifetime := flags.Duration("lifetime", apitoken.Lifetime, "how long the token lasts")
	if err := flags.Parse(args); err != nil {
		return usageError{errFlags}
	}
	if *keyFile == "" || *issuer == "" || *audience == "" || flags.NArg() > 0 {
		return usageError{errors.New("sign needs -key, -issuer, and -audience, and takes no other argument")}
	}
	if *person == "" && (*roles != "" || *email != "") {
		return usageError{errors.New("-email and -roles belong to a person; give -person too")}
	}
	if *person != "" && *email == "" {
		return usageError{errors.New("a token of a person names the email address of the person; give -email too")}
	}
	text, err := os.ReadFile(filepath.Clean(*keyFile))
	if err != nil {
		return err
	}
	key, err := apitoken.ParsePrivateKey(string(text))
	if err != nil {
		return fmt.Errorf("%s: %w", *keyFile, err)
	}
	signer, err := apitoken.NewSigner(*issuer, key)
	if err != nil {
		return err
	}
	var token string
	if *person == "" {
		token, err = signer.Process(*audience, *lifetime)
	} else {
		token, err = signer.Person(*audience, *person, *email, split(*roles), *lifetime)
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, token)
	return err
}

// split returns the roles in a list separated by commas, without blanks.
func split(list string) []string {
	var roles []string
	for role := range strings.SplitSeq(list, ",") {
		if role = strings.TrimSpace(role); role != "" {
			roles = append(roles, role)
		}
	}
	return roles
}
