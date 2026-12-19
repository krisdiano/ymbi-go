SHELL := /bin/bash
.PHONY: deploy install upgrade status logs
deploy install upgrade:
	bash install.sh
status:
	systemctl status ymbi-go.service --no-pager
logs:
	journalctl -u ymbi-go.service -n 100 --no-pager
