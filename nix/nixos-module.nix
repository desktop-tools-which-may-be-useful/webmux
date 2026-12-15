{
  config,
  lib,
  pkgs,
  webmuxPackage ? null,
  ...
}:

let
  cfg = config.services.webmux;

  userInfo = config.users.users.${cfg.user} or { };
  home = userInfo.home or cfg.stateDir;

  # `users.users.<name>.shell` is a shell package unless a host pinned a plain
  # path. WebMux uses `$SHELL` verbatim as the "Shell" launch preset, so a
  # store directory would fail with EACCES; resolve it like `/etc/passwd` does.
  shellOption = userInfo.shell or null;
  shell =
    if shellOption == null then
      "${pkgs.bashInteractive}/bin/bash"
    else if lib.isDerivation shellOption && shellOption ? shellPath then
      "/run/current-system/sw${shellOption.shellPath}"
    else
      toString shellOption;

  listen = "${cfg.host}:${toString cfg.port}";
  configPath = "${cfg.stateDir}/config.toml";
  useStateDirectory = builtins.dirOf cfg.stateDir == "/var/lib";
  webmuxExe = if cfg.package != null then lib.getExe cfg.package else "${pkgs.coreutils}/bin/false";

  connectorType = lib.types.submodule {
    options = {
      executable = lib.mkOption {
        type = lib.types.str;
        description = "Connector executable basename checked by WebMux.";
      };
      title = lib.mkOption {
        type = lib.types.str;
        description = "Connector name shown in installation notices.";
      };
      installCommand = lib.mkOption {
        type = lib.types.str;
        description = "Command shown to install the connector.";
      };
      docsUrl = lib.mkOption {
        type = lib.types.str;
        description = "HTTP(S) connector installation documentation URL.";
      };
      verifiedVersion = lib.mkOption {
        type = lib.types.nullOr lib.types.str;
        default = null;
        description = "Optional connector version verified by this declaration.";
      };
    };
  };

  commandType = lib.types.submodule {
    options = {
      match = lib.mkOption {
        type = lib.types.nonEmptyListOf lib.types.str;
        description = "Complete command argv WebMux matches exactly.";
      };
      acp = lib.mkOption {
        type = lib.types.nonEmptyListOf lib.types.str;
        description = "Complete argv WebMux uses to launch this form's ACP server.";
      };
      resume = lib.mkOption {
        type = lib.types.nonEmptyListOf lib.types.str;
        description = "Complete argv prefix WebMux uses to resume this form; it appends the session ID.";
      };
      launcher = lib.mkOption {
        type = lib.types.nullOr lib.types.str;
        default = null;
        description = "Root process executable retained by a wrapper, such as bwrap.";
      };
      connector = lib.mkOption {
        type = lib.types.nullOr connectorType;
        default = null;
        description = "Optional separately installed ACP connector metadata for this command.";
      };
      pretrust = lib.mkOption {
        type = lib.types.nullOr (lib.types.nonEmptyListOf lib.types.str);
        default = null;
        description = ''
          Optional agent-owned idempotent folder-trust command (complete
          argv). With agent_pretrust on, WebMux runs it once in the session
          directory and environment before the ACP start; every storage
          detail belongs to the command. A multi-instance prefix runs it
          inside the account's own sandbox.
        '';
      };
    };
  };

  agentType = lib.types.submodule {
    options = {
      title = lib.mkOption {
        type = lib.types.str;
        description = "Display name for this external ACP agent.";
      };
      icon = lib.mkOption {
        type = lib.types.str;
        default = "terminal";
        description = "WebMux launch-config icon key.";
      };
      processExecutables = lib.mkOption {
        type = lib.types.nonEmptyListOf lib.types.str;
        description = "Executable base names the running process may use.";
      };
      commands = lib.mkOption {
        type = lib.types.nonEmptyListOf commandType;
        description = "Direct and wrapped command forms, each with complete ACP and resume argv.";
      };
    };
  };

  cleanConnector = connector: lib.filterAttrs (_: value: value != null) connector;
  cleanCommand =
    command:
    lib.filterAttrs (_: value: value != null) (
      command
      // lib.optionalAttrs (command.connector != null) {
        connector = cleanConnector command.connector;
      }
    );

  acpAgentsJSON = builtins.toJSON (
    lib.mapAttrs (
      _: agent:
      agent
      // {
        commands = map cleanCommand agent.commands;
      }
    ) cfg.acpAgents
  );

  # Seed the config once and keep it afterwards: it holds the credentials and
  # user edits. Rewriting it on every activation would log out every browser.
  seedConfig = pkgs.writeShellScript "webmux-config-init" ''
    set -eu
    if [ -s ${lib.escapeShellArg configPath} ]; then
      exit 0
    fi
    exec ${webmuxExe} config init \
      --config ${lib.escapeShellArg configPath} \
      --listen ${lib.escapeShellArg listen}
  '';
in
{
  options.services.webmux = {
    enable = lib.mkEnableOption "WebMux persistent browser terminal server";

    package = lib.mkOption {
      type = lib.types.nullOr lib.types.package;
      default = webmuxPackage;
      description = ''
        WebMux package. The flake module sets this to `packages.<system>.webmux-acp`;
        a direct import needs an explicit package.
      '';
    };

    user = lib.mkOption {
      type = lib.types.str;
      example = "alice";
      description = ''
        Existing login account the service and every terminal session run as.
        Sessions inherit this account's HOME, agent logins and profiles, so the
        module never creates a dedicated system account.
      '';
    };

    group = lib.mkOption {
      type = lib.types.str;
      default = "users";
      description = "Primary group of `user`; must already exist.";
    };

    host = lib.mkOption {
      type = lib.types.str;
      default = "127.0.0.1";
      example = "0.0.0.0";
      description = ''
        Address WebMux binds to. The default is loopback only; binding to
        `0.0.0.0` exposes the terminal to the network, so restrict it with a
        firewall or trusted VPN and keep the access credentials private.
      '';
    };

    port = lib.mkOption {
      type = lib.types.port;
      default = 7681;
      description = "Port WebMux serves HTTP and WebSocket on.";
    };

    stateDir = lib.mkOption {
      type = lib.types.str;
      default = "/var/lib/webmux";
      description = ''
        Writable directory holding `config.toml` (including credentials) and the
        upstream state directory. Paths directly below `/var/lib` are managed
        by systemd; other paths are created by an activation script.
      '';
    };

    extraArgs = lib.mkOption {
      type = lib.types.listOf lib.types.str;
      default = [ ];
      example = [
        "--log-file"
        "/var/lib/webmux/webmux.log"
      ];
      description = "Extra arguments appended to `webmux serve`.";
    };

    environment = lib.mkOption {
      type = lib.types.attrsOf lib.types.str;
      default = { };
      example = {
        LANG = "C.UTF-8";
      };
      description = ''
        Extra environment variables passed to the server and its sessions.
        External ACP agent declarations use `acpAgents` instead of setting
        `WEBMUX_ACP_AGENTS` here.
      '';
    };

    acpAgents = lib.mkOption {
      type = lib.types.attrsOf agentType;
      default = { };
      example = {
        example-acp = {
          title = "Example ACP";
          icon = "terminal";
          processExecutables = [ "example-acp" ];
          commands = [
            {
              match = [ "example-acp" ];
              acp = [
                "example-acp"
                "--acp"
              ];
              resume = [
                "example-acp"
                "--resume"
              ];
            }
          ];
        };
      };
      description = ''
        External ACP agents passed to the ACP-capable WebMux build through
        `WEBMUX_ACP_AGENTS`. Attribute names are stable agent keys; every
        command declares the full matched, ACP and resume argv so direct and
        wrapped forms keep the same identity and state. `connector` is optional
        per command; null or omitted means no installation check, and it never
        participates in argv inference. WebMux appends the session ID to each
        `resume` array.
      '';
    };

    openFirewall = lib.mkOption {
      type = lib.types.bool;
      default = false;
      description = ''
        Whether to open `port` in the host firewall. Enable only when the
        network is trusted or a proxy in front provides its own access control.
      '';
    };
  };

  config = lib.mkIf cfg.enable {
    assertions = [
      {
        assertion = cfg.package != null;
        message = "services.webmux.package must be set when the module is imported without the flake wrapper.";
      }
      {
        assertion = builtins.hasAttr cfg.user config.users.users;
        message = ''
          services.webmux.user is set to "${cfg.user}", but that user is not defined.
          WebMux must run as an existing login account so sessions inherit its HOME
          and agent logins.
        '';
      }
      {
        assertion = builtins.hasAttr cfg.group config.users.groups;
        message = "services.webmux.group is set to \"${cfg.group}\", but that group is not defined.";
      }
    ];

    systemd.services.webmux = {
      description = "WebMux persistent browser terminal server";
      documentation = [ "https://github.com/mzdluo123/webmux" ];
      after = [ "network-online.target" ];
      wants = [ "network-online.target" ];
      wantedBy = [ "multi-user.target" ];

      environment = {
        HOME = home;
        SHELL = shell;
        XDG_STATE_HOME = cfg.stateDir;
      }
      // cfg.environment
      // lib.optionalAttrs (cfg.acpAgents != { }) {
        WEBMUX_ACP_AGENTS = acpAgentsJSON;
      };

      # Sessions need the same tools and profiles a console login finds; the
      # NixOS service default PATH only has coreutils/findutils/grep/sed/systemd.
      path = [
        pkgs.git
        pkgs.openssh
      ]
      ++ map (
        profile:
        lib.replaceStrings
          [
            "$HOME"
            "$USER"
            "\${XDG_STATE_HOME}"
          ]
          [
            home
            cfg.user
            "${home}/.local/state"
          ]
          profile
      ) config.environment.profiles
      ++ [ "/run/wrappers" ];

      serviceConfig = {
        Type = "exec";
        User = cfg.user;
        Group = cfg.group;
        WorkingDirectory = home;
        ExecStartPre = seedConfig;
        ExecStart = lib.escapeShellArgs (
          [
            webmuxExe
            "serve"
            "--config"
            configPath
            # Always passed: a seeded config keeps its original port.
            "--listen"
            listen
          ]
          ++ cfg.extraArgs
        );
        Restart = "on-failure";
        RestartSec = 2;
        # Signal only `webmux serve`; PTY Sidecar processes stay alive in the
        # cgroup so ordinary terminals reattach after a restart.
        KillMode = "process";
        TimeoutStopSec = "15s";
        UMask = "0077";
      }
      // lib.optionalAttrs useStateDirectory {
        StateDirectory = [ (builtins.baseNameOf cfg.stateDir) ];
        StateDirectoryMode = "0700";
      }
      // lib.optionalAttrs (!useStateDirectory) {
        ReadWritePaths = [ cfg.stateDir ];
      };
    };

    system.activationScripts.webmux = lib.mkIf (!useStateDirectory) (
      lib.stringAfter [ "users" ] ''
        install -d -m 0700 -o ${cfg.user} -g ${cfg.group} ${lib.escapeShellArg cfg.stateDir}
      ''
    );

    networking.firewall = lib.mkIf cfg.openFirewall {
      allowedTCPPorts = [ cfg.port ];
    };
  };
}
