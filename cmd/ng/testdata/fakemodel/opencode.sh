# Points OpenCode at the fake model, with a model OpenCode knows without asking its own service, then runs it.
config=$HOME/.config/opencode/opencode.json
jq '. + {model: "anthropic/claude-sonnet-5", providers: {anthropic: {settings: {baseURL: "http://127.0.0.1:8099/v1"}}}}' "$config" >"$config.new"
mv "$config.new" "$config"
exec "$@"
