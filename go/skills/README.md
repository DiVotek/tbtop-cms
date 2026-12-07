# Agent skills

`skills/<name>/` holds agent skills for apps that use this module, versioned with it.
Copy one into an app's `.agents/skills/` (Laravel for Go's skill folder):

```sh
cp -r "$(go list -m -f '{{.Dir}}' github.com/DiVotek/tbtop-cms/go)/skills/tbtop-cms-go" .agents/skills/
chmod -R u+w .agents/skills/tbtop-cms-go   # the module cache is read-only
```
