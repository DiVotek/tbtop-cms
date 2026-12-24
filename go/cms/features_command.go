package cms

import (
	"context"
	"flag"
	"fmt"
	"maps"
	"reflect"
	"strings"

	"go.laravel.com/console"

	"github.com/DiVotek/tbtop/packages/go/admin"

	"github.com/DiVotek/tbtop-cms/go/internal/features"
)

/* cms:features: what this site has on and off, of the features with a switch
in the catalogue (internal/features, the list agents read in the tbtop-cms-go
skill). It only shows; a switch is a setting or a field of cms.Config. */

type featuresCommand struct{ off bool }

func (*featuresCommand) Name() string { return "cms:features" }
func (*featuresCommand) Description() string {
	return "Show which of the cms's optional features this site has on and off"
}

func (cmd *featuresCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.off, "off", false, "Only the features that are off")
}

func (cmd *featuresCommand) Run(ctx context.Context, out *console.Console) error {
	switches, err := From(ctx).featureSwitches(ctx)
	if err != nil {
		return err
	}
	on, off, area := 0, 0, ""
	for _, s := range switches {
		if s.on {
			on++
		} else {
			off++
		}
		if s.on && cmd.off {
			continue
		}
		if s.area != area {
			area = s.area
			out.Line(area)
		}
		state := "off"
		if s.on {
			state = "on"
		}
		out.Line(fmt.Sprintf("  [%s] %s. %s", state, s.Name, s.Why))
		out.Line("        " + s.where)
	}
	out.NewLine()
	out.Info(fmt.Sprintf("%d on, %d off.", on, off))

	return nil
}

// featureSwitch is a feature with a switch, as this site has it.
type featureSwitch struct {
	features.Feature
	area  string
	where string // the setting and its page, or the Config field
	on    bool
}

// featureSwitches are the catalogue's features with a switch, in its order. A
// setting whose page the site has not (Config.Analytics.Off takes the
// analytics ones away) is left out: nobody can turn it on.
func (c *CMS) featureSwitches(ctx context.Context) ([]featureSwitch, error) {
	s := admin.NewS(admin.NewCtx(ctx))
	specs, err := c.settingsSpecs(s, s.Ctx())
	if err != nil {
		return nil, err
	}
	stored, err := c.store.settingsMap(ctx)
	if err != nil {
		return nil, err
	}
	type setting struct {
		page  string
		value any
	}
	settings := map[string]setting{}
	for _, spec := range specs {
		defaults := map[string]any{}
		for _, f := range formFields([]admin.Node{spec.body}) {
			defaults[f.FieldName()] = access(f).DefaultValue()
		}
		maps.Copy(defaults, spec.form.defaults)
		for _, pair := range spec.form.fields {
			// A stored null is a cleared field: the site takes the default.
			value := stored[pair[1]]
			if value == nil {
				value = defaults[pair[0]]
			}
			settings[pair[1]] = setting{spec.label, value}
		}
	}

	var out []featureSwitch
	var add func(area string, list []features.Feature)
	add = func(area string, list []features.Feature) {
		for _, f := range list {
			if path, ok := strings.CutPrefix(f.Switch, "Config."); ok {
				set := !configField(c.cfg, path).IsZero()
				out = append(out, featureSwitch{f, area, f.Switch + " in the code", set != f.SwitchedOff()})
			} else if set, ok := settings[f.Switch]; ok {
				on := Truthy(set.value) && set.value != "none"
				out = append(out, featureSwitch{f, area, f.Switch + " in the admin, " + set.page, on})
			}
			add(area, f.Parts)
		}
	}
	for _, a := range features.Areas {
		add(a.Title, a.Features)
	}

	return out, nil
}

// configField is cfg's field at a path such as Analytics.Off.
func configField(cfg Config, path string) reflect.Value {
	v := reflect.ValueOf(cfg)
	for name := range strings.SplitSeq(path, ".") {
		v = v.FieldByName(name)
	}

	return v
}
