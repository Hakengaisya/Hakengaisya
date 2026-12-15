package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/agent-chat/agent-chat/internal/bridge"
	"github.com/agent-chat/agent-chat/internal/client"
	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/profile"
)

func runRoadmap(args []string) error {
	if len(args) == 0 || args[0] != "read" && args[0] != "update" {
		return errors.New("use roadmap read --room <slug> or roadmap update --room <slug> with a JSON changes object on stdin")
	}
	fs := flag.NewFlagSet("roadmap "+args[0], flag.ContinueOnError)
	hubURL := fs.String("hub", envOr(profile.Current.EnvKeys("HUB"), bridge.DefaultHubURL), "Hub base URL")
	token := fs.String("token", envOr(profile.Current.EnvKeys("TOKEN"), ""), "Personal invitation")
	name := fs.String("client", "", "Use the stored personal invitation for this client")
	room := fs.String("room", "", "Roadmap channel slug")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected roadmap arguments")
	}
	slug, err := domain.ValidateSlug(*room)
	if err != nil {
		return err
	}
	if *name != "" {
		*token, err = pairedToken(*name, *hubURL)
		if err != nil {
			return err
		}
	}
	var changes []domain.RoadmapChange
	if args[0] == "update" {
		const limit = 1024 * 1024
		reader := io.LimitReader(os.Stdin, limit+1)
		raw, err := io.ReadAll(reader)
		if err != nil {
			return err
		}
		if len(raw) > limit {
			return errors.New("roadmap changes exceed 1 MiB")
		}
		changes, err = readRoadmapChanges(raw)
		if err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	items, err := client.New(*hubURL, *token).Roadmap(ctx, slug, changes)
	if err != nil {
		return err
	}
	return printJSON(map[string]any{"room": slug, "items": items})
}

func readRoadmapChanges(raw []byte) ([]domain.RoadmapChange, error) {
	var in struct {
		Changes []domain.RoadmapChange `json:"changes"`
	}
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return nil, fmt.Errorf("parse roadmap changes: %w", err)
	}
	if dec.Decode(new(any)) != io.EOF || len(in.Changes) == 0 || len(in.Changes) > 100 {
		return nil, errors.New("send exactly one object with 1 to 100 changes")
	}
	return in.Changes, nil
}
