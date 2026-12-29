package cli

import (
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/spf13/cobra"

	"github.com/will-wright-eng/rhapsode/internal/api"
)

func (a *app) projects(root *cobra.Command) {
	one := cobra.MaximumNArgs(1)
	required := cobra.ExactArgs(1)
	add := a.command(root, "add <name>", "Create a project and link this folder", required, a.add)
	add.Flags().Bool("no-link", false, "Skip the folder link")
	edit := a.command(root, "edit [project]", "Change project details", one, a.edit)
	for _, key := range []string{"name", "slug", "description", "kind"} {
		edit.Flags().String(key, "", "New project "+key)
	}
	edit.Flags().StringArray("tag", nil, "Add a key:value tag")
	edit.Flags().StringArray("untag", nil, "Remove a key:value tag")
	edit.Flags().StringArray("add-remote", nil, "Attach a Git remote")
	a.owner(a.command(root, "confirm [project]", "Accept a project", one, func(_ *cobra.Command, args []string) (any, error) {
		key, err := a.project(args)
		if err != nil {
			return nil, err
		}
		return a.request("PATCH", projectPath(key), map[string]bool{"confirmed": true})
	}))
	merge := a.command(root, "merge <project>", "Permanently merge projects", required, func(cmd *cobra.Command, args []string) (any, error) {
		return a.request("POST", projectPath(args[0])+"/merge", map[string]string{"into": flagString(cmd, "into")})
	})
	merge.Flags().String("into", "", "Target project")
	merge.MarkFlagRequired("into")
	a.owner(merge)
	ref := group(root, "ref", "Manage project references")
	create := a.command(ref, "add [project]", "Add a reference", one, func(cmd *cobra.Command, args []string) (any, error) {
		key, err := a.project(args)
		if err != nil {
			return nil, err
		}
		body := api.ReferenceInput{Type: flagString(cmd, "type"), URI: flagString(cmd, "uri"), Label: flagString(cmd, "label")}
		return a.request("POST", projectPath(key)+"/references", body)
	})
	create.Flags().String("type", "", "repo, doc, deployment, session or other")
	create.Flags().String("uri", "", "Reference URI")
	create.Flags().String("label", "", "Reference label")
	create.MarkFlagRequired("type")
	create.MarkFlagRequired("uri")
	remove := a.command(ref, "rm [project]", "Remove a reference", one, func(cmd *cobra.Command, args []string) (any, error) {
		key, err := a.project(args)
		if err != nil {
			return nil, err
		}
		_, err = a.request("DELETE", projectPath(key)+"/references/"+url.PathEscape(flagString(cmd, "id")), nil)
		return nil, err
	})
	remove.Flags().String("id", "", "Reference id")
	remove.MarkFlagRequired("id")
	a.command(root, "link <project>", "Link this folder to a project", required, func(_ *cobra.Command, args []string) (any, error) {
		var d api.Details
		if err := a.get(projectPath(args[0]), &d); err != nil {
			return nil, err
		}
		return map[string]any{}, a.link(d.Project.ID)
	})
	a.command(root, "unlink", "Remove the local project link", cobra.NoArgs, func(_ *cobra.Command, _ []string) (any, error) {
		return map[string]any{}, a.link("")
	})
	a.command(root, "kinds", "List project kinds", cobra.NoArgs, func(_ *cobra.Command, _ []string) (any, error) {
		return a.request("GET", "kinds", nil)
	})
}

func (a *app) add(cmd *cobra.Command, args []string) (any, error) {
	repo, err := a.repository()
	if err != nil {
		return nil, err
	}
	body := api.ProjectInput{Name: args[0], Tags: []string{}, Identities: []api.Identity{}}
	if repo.remote != "" {
		body.Identities = append(body.Identities, api.Identity{Type: "remote", Value: repo.remote})
	}
	result, err := a.request("POST", "projects", body)
	if err != nil || flagBool(cmd, "no-link") {
		return result, err
	}
	var p api.Project
	if err = json.Unmarshal(result, &p); err != nil {
		return nil, err
	}
	if err = a.link(p.ID); err != nil {
		return nil, fmt.Errorf("Created %s but could not link it: %w", p.ID, err)
	}
	return result, nil
}

func (a *app) edit(cmd *cobra.Command, args []string) (any, error) {
	body := map[string]any{}
	for _, key := range []string{"name", "slug", "description", "kind"} {
		if cmd.Flags().Changed(key) {
			body[key] = flagString(cmd, key)
		}
	}
	if body["kind"] == "" {
		body["kind"] = nil
	}
	for name, field := range map[string]string{"tag": "add_tags", "untag": "remove_tags"} {
		if cmd.Flags().Changed(name) {
			body[field], _ = cmd.Flags().GetStringArray(name)
		}
	}
	remotes, _ := cmd.Flags().GetStringArray("add-remote")
	var identities []api.Identity
	for _, raw := range remotes {
		remote, ok := api.Remote(raw)
		if !ok {
			return nil, usage("Invalid Git remote")
		}
		identities = append(identities, api.Identity{Type: "remote", Value: remote})
	}
	if len(identities) > 0 {
		body["add_identities"] = identities
	}
	if len(body) == 0 {
		return nil, usage("Specify at least one field to edit")
	}
	key, err := a.project(args)
	if err != nil {
		return nil, err
	}
	return a.request("PATCH", projectPath(key), body)
}
