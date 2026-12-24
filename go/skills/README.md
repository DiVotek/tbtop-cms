# Agent skills

`skills/<name>/` holds agent skills for apps that use this module, versioned with it and embedded in
it (`CMS.Skills()`). The admin's `skills:install` command writes them, with the admin's own, into the
app's `.agents/skills/`:

```sh
laravel skills:install          # install or update after go get -u
laravel skills:install --check  # CI: fails when an installed skill is out of date
```

`tbtop-cms-go/features.md` is written by a test from `internal/features` and the code: edit those, then
run `UPDATE_FEATURES=1 go test ./cms -run TestFeatures`.
