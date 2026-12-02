# todo-omarchy: build and install the binary, the shell plugin and the sync units.
PREFIX     ?= $(HOME)/.local
BIN        := $(PREFIX)/bin/todo
PLUGIN_DIR := $(HOME)/.config/omarchy/plugins/pierooo.todo
UNIT_DIR   := $(HOME)/.config/systemd/user
VERSION    ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

.PHONY: all build test install install-bin install-plugin install-units install-network-hook uninstall clean

all: build

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=$(VERSION)" -o bin/todo ./cmd/todo

test:
	go vet ./...
	go test ./...

install: install-bin install-plugin install-units

install-bin: build
	install -Dm755 bin/todo $(BIN)

# Copies (not symlinks: the shell refuses symlinked plugins). Saving
# here hot-reloads the plugin in the running shell.
install-plugin:
	omarchy plugin validate plugin
	mkdir -p $(PLUGIN_DIR)
	rsync -a --delete plugin/ $(PLUGIN_DIR)/
	# Third-party plugins start disabled; enable and place next to the Pomodoro (idempotent).
	omarchy plugin enable pierooo.todo --section centerEnd --after pierooo.pomodoro \
		|| omarchy plugin enable pierooo.todo --section centerEnd

install-units:
	install -Dm644 -t $(UNIT_DIR) contrib/systemd/todo-sync.service contrib/systemd/todo-sync.timer contrib/systemd/todo-sync-now.service
	systemctl --user daemon-reload
	systemctl --user enable --now todo-sync.timer

# Root step: NetworkManager dispatcher hook (sync after resume / network up).
install-network-hook:
	sed 's/@TODO_USER@/$(USER)/' contrib/networkmanager/90-todo-sync > bin/90-todo-sync
	sudo install -Dm755 bin/90-todo-sync /etc/NetworkManager/dispatcher.d/90-todo-sync

uninstall:
	-systemctl --user disable --now todo-sync.timer
	rm -f $(UNIT_DIR)/todo-sync.service $(UNIT_DIR)/todo-sync.timer $(UNIT_DIR)/todo-sync-now.service
	-omarchy plugin disable pierooo.todo
	rm -rf $(PLUGIN_DIR)
	rm -f $(BIN)
	@echo "Root hook (if installed): sudo rm /etc/NetworkManager/dispatcher.d/90-todo-sync"
	@echo "Your tasks are kept in ~/.local/share/todo/"

clean:
	rm -rf bin
