package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"strings"
	"sync"
	"text/tabwriter"

	"github.com/charmbracelet/x/term"

	"github.com/jenmud/gorun/internal/store"
)

// savedSecret looks up a saved secret in the history database, for gorun.Config.Secrets. The
// database is opened for the first one, and stays open until gorun exits.
var savedSecret = func() func(string) (string, bool, error) {
	open := sync.OnceValues(func() (*store.Store, error) { return store.Open(getHistoryDBPath()) })
	return func(name string) (string, bool, error) {
		st, err := open()
		if err != nil {
			return "", false, fmt.Errorf("open the saved secrets: %w", err)
		}
		return st.Secret(context.Background(), name)
	}
}()

// secretCommand is gorun secret: it lists, saves and deletes secrets. It never prints a value.
func secretCommand(ctx context.Context, args []string) error {
	st, err := store.Open(getHistoryDBPath())
	if err != nil {
		return fmt.Errorf("open the saved secrets: %w", err)
	}
	defer func() { _ = st.Close() }()

	action, args := "list", args
	if len(args) > 0 {
		action, args = args[0], args[1:]
	}
	switch {
	case action == "list" && len(args) == 0:
		return listSecrets(ctx, os.Stdout, st)
	case action == "reset" && len(args) == 0:
		return resetSecrets(ctx, os.Stdin, os.Stdout, st)
	case action == "set" && len(args) == 1:
		name, err := store.SecretName(args[0])
		if err != nil {
			return usageError{err.Error()}
		}
		value, err := readSecret(name, os.Stdin, os.Stderr, term.IsTerminal(os.Stdin.Fd()))
		if err != nil {
			return err
		}
		return setSecret(ctx, os.Stdout, st, name, value)
	case action == "set" && len(args) > 1:
		return usageErrorf("gorun secret set takes only a name: it asks for the value, so that stays out of your shell's history")
	case (action == "rm" || action == "delete") && len(args) == 1:
		found, err := st.DeleteSecret(ctx, args[0])
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("no secret called %s is saved; gorun secret list shows them", strings.ToUpper(args[0]))
		}
		fmt.Printf("deleted %s\n", strings.ToUpper(args[0]))
		return nil
	case action == "set" || action == "rm" || action == "delete":
		return usageErrorf("gorun secret %s needs one name, such as DB_PASSWORD", action)
	}
	return usageErrorf("gorun secret takes set NAME, list, rm NAME or reset; see gorun help secret")
}

// resetSecrets deletes what was encrypted with a key that is lost, once the person types yes.
func resetSecrets(ctx context.Context, in io.Reader, w io.Writer, st *store.Store) error {
	names, err := st.Unreadable(ctx)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		fmt.Fprintln(w, "nothing to reset: gorun can read everything it saved")
		return nil
	}
	fmt.Fprintf(w, "These can't be read with the key in %s:\n  %s\nIf you still have the right key, put it there instead. Type yes to delete them for good: ", st.SecretKeyPath(), strings.Join(names, "\n  "))
	answer, _ := bufio.NewReader(in).ReadString('\n')
	if strings.TrimSpace(answer) != "yes" {
		fmt.Fprintln(w, "\nnothing deleted")
		return nil
	}
	if err := st.ForgetUnreadable(ctx); err != nil {
		return err
	}
	fmt.Fprintln(w, "deleted; save them again, and restart gorun web if it is running")
	return nil
}

// readSecret reads a secret's value: typed, without showing it, or from a file or a pipe.
func readSecret(name string, in *os.File, prompt io.Writer, interactive bool) (string, error) {
	if !interactive {
		data, err := io.ReadAll(io.LimitReader(in, 1<<20))
		return string(data), err
	}
	fmt.Fprintf(prompt, "%s (typing doesn't show; for a file such as a key: gorun secret set %s < FILE): ", name, name)
	value, err := term.ReadPassword(in.Fd())
	fmt.Fprintln(prompt)
	if err != nil {
		return "", fmt.Errorf("read the value: %w", err)
	}
	if len(value) == 0 {
		return "", errors.New("nothing typed, so nothing was saved")
	}
	return string(value), nil
}

func setSecret(ctx context.Context, w io.Writer, st *store.Store, name, value string) error {
	by := ""
	if u, err := user.Current(); err == nil {
		by = u.Username
	}
	name, err := st.SetSecret(ctx, name, value, by)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "saved %s. A task reads it with:\n  envvars = { %s = \"$%s\" }\n", name, name, name)
	return nil
}

func listSecrets(ctx context.Context, w io.Writer, st *store.Store) error {
	secrets, err := st.Secrets(ctx)
	if err != nil {
		return err
	}
	if len(secrets) == 0 {
		fmt.Fprintln(w, "no secrets saved; gorun secret set NAME saves one")
		return nil
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	unreadable := false
	for _, s := range secrets {
		line := s.Name + "\tsaved " + s.UpdatedAt.Local().Format("2006-01-02 15:04")
		if s.UpdatedBy != "" {
			line += " by " + s.UpdatedBy
		}
		if !s.Readable {
			line, unreadable = line+"\tcan't be read", true
		}
		fmt.Fprintln(tw, line)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	if unreadable {
		fmt.Fprintf(w, "\nThe key they were encrypted with isn't in %s. Copy it there from the gorun that saved them, or if it is lost for good, run gorun secret reset and save them again.\n", st.SecretKeyPath())
	}
	return nil
}
