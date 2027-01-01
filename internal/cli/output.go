package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

type object = map[string]any

func nested(v object, key string) object {
	obj, _ := v[key].(object)
	return obj
}

func render(out io.Writer, value any) error {
	if report, ok := value.(*setupReport); ok {
		report.print(out)
		return nil
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	var obj object
	if err = json.Unmarshal(data, &obj); err != nil {
		return err
	}
	printObject(out, obj)
	return nil
}

func printObject(w io.Writer, v object) {
	switch {
	case v["items"] != nil:
		items, _ := v["items"].([]any)
		if len(items) == 0 {
			fmt.Fprintln(w, "No results.")
		}
		for _, item := range items {
			if obj, ok := item.(object); ok {
				printObject(w, obj)
			} else {
				fmt.Fprintln(w, item)
			}
		}
		if v["next_cursor"] != nil {
			fmt.Fprintln(w, "Next page: --cursor", v["next_cursor"])
		}
	case v["queued"] != nil:
		fmt.Fprintln(w, "Queued", v["id"])
	case v["state"] != nil:
		fmt.Fprintln(w, v["id"], v["state"], v["url"])
		if p, ok := v["problem"].(object); ok {
			fmt.Fprintln(w, " ", p["detail"])
		}
	case v["reason"] != nil && v["path"] != nil:
		fmt.Fprint(w, v["path"], " · ", v["reason"])
		if v["slug"] != nil {
			fmt.Fprint(w, " · ", v["slug"])
		}
		if v["status"] != nil {
			fmt.Fprint(w, " · ", v["status"])
		}
		if v["branch"] != nil {
			fmt.Fprint(w, " · ", v["branch"])
		}
		fmt.Fprintln(w, " · ", v["commit"])
		if v["last_commit"] != nil {
			fmt.Fprintln(w, "  Latest checkpoint was at", v["last_commit"])
		}
		if activity := nested(v, "evidence"); activity != nil {
			for _, key := range []string{"commits", "changed_files"} {
				items, _ := activity[key].([]any)
				for _, item := range items {
					fmt.Fprintln(w, "  "+strings.ReplaceAll(strings.TrimSuffix(key, "s"), "_", " ")+":", item)
				}
			}
		}
	case v["reason"] != nil:
		fmt.Fprintln(w, nested(v, "project")["slug"], v["reason"], v["detail"])
	case v["checkpoint"] != nil:
		fmt.Fprintln(w, "Recorded", nested(v, "checkpoint")["id"], "for", nested(v, "project")["slug"])
	case v["checkpoints"] != nil:
		p := nested(v, "project")
		printObject(w, p)
		fmt.Fprintln(w, p["id"])
		if p["description"] != "" {
			fmt.Fprintln(w, p["description"])
		}
		items, _ := v["checkpoints"].([]any)
		for _, item := range items {
			if obj, ok := item.(object); ok {
				printObject(w, obj)
			}
		}
	case v["slug"] != nil:
		status := v["status"]
		if status == nil {
			status = "no status"
		}
		fmt.Fprint(w, v["slug"], " · ", status, " · ", v["name"], "\n")
	case v["summary"] != nil:
		fmt.Fprintln(w, v["occurred_at"], v["agent"], v["source"], v["event"], v["summary"], v["id"])
		if v["corrected_by"] != nil {
			fmt.Fprintln(w, "  corrected by", v["corrected_by"])
		}
	case v["context"] != nil:
		fmt.Fprintln(w, v["context"])
	case v["instructions"] != nil:
		fmt.Fprintln(w, v["instructions"])
	case v["version"] != nil:
		fmt.Fprintln(w, v["version"])
	case v["hostname"] != nil:
		if v["health"] != nil {
			fmt.Fprintln(w, "Server", nested(v, "health")["machine"], "· Local", v["hostname"], "· Clock offset", v["clock_offset_ms"], "ms")
		} else {
			fmt.Fprintln(w, "Server unavailable · Local", v["hostname"])
		}
		if v["project"] != nil {
			fmt.Fprintln(w, "Project", v["project"])
		} else {
			fmt.Fprintln(w, "Project unknown until the server is available")
		}
		q := nested(v, "queue")
		fmt.Fprintln(w, q["waiting"], "waiting,", q["rejected"], "rejected")
	case v["config_path"] != nil:
		fmt.Fprintln(w, "Server", v["server"])
		fmt.Fprintln(w, "Config", v["config_path"])
		fmt.Fprintln(w, "Queue", v["queue_path"])
		for dir, id := range nested(v, "links") {
			fmt.Fprintln(w, dir, id)
		}
	default:
		fmt.Fprintln(w, "Done.")
	}
}
