// A module of its own, as only this reads YAML: the server does without it.
module github.com/kanggu12/dcimsum/scripts/devicetypes

go 1.26.10

toolchain go1.26.12

require (
	github.com/kanggu12/dcimsum v0.0.0
	gopkg.in/yaml.v3 v3.0.1
)

replace github.com/kanggu12/dcimsum => ../..
