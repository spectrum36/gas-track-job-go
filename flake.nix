{
  description = "gas tracking flake";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
  };

  outputs = { self, nixpkgs }: 
    let
      supportedSystems = [ "x86_64-linux" "aarch64-linux" ];
      forAll = f: nixpkgs.lib.genAttrs supportedSystems (s: f nixpkgs.legacyPackages.${s});
    in {
      devShells = forAll (pkgs: {
        default = pkgs.mkShell {
          packages = with pkgs; [
            gcc
            go
            gopls
            go-tools
            delve
          ];
        };      
      });
      packages = forAll (pkgs: {
        default = pkgs.buildGoModule {
          pname = "gasTrack";
          version = "0.1.0";
          src = ./.;
          vendorHash = "sha256-893ol3BW92f6WQpXA/VDEVPRc7tezfit72lUL43G0j4=";
        };
      }); 
      nixosModules.default = { config, lib, pkgs, ... }: 
        let
          yaml = pkgs.formats.yaml {};
          sys = pkgs.stdenv.hostPlatform.system;
          cfg = config.services.gasTrack;
        in {
          options.services.gasTrack = {
            enable = lib.mkEnableOption "gasTrack";
            settings = lib.mkOption {
              type = yaml.type;
              default = {
                pubUrl = "http://127.0.0.1";
                privUrl = "http://127.0.0.1";
                alertUrl = "http://127.0.0.1";
                db = "/var/lib/gasTrack/gas.db"; 
                debug = false;
              };
            };
            interval = lib.mkOption {
              type = lib.types.str;
              default = "*-*-* *:00:00";
            };
            conf = lib.mkOption {
              type = lib.types.str;
              default = "/etc/gasTrack/config.yaml";
            };
          };
          config = lib.mkMerge [ (lib.mkIf cfg.enable {
            environment.etc."gasTrack/config.yaml".source = yaml.generate "config.yaml" cfg.settings;
            systemd = {
              services.gasTrack = {
                script = "${self.packages.${sys}.default}/bin/gasTrack --config ${cfg.conf}";
                serviceConfig = {
                  Type = "oneshot";
                  User = "root";
                  StateDirectory = "gasTrack";
                };
                unitConfig.X-OnlyManualStart = true;
              };
              timers.gasTrack = {
                wantedBy = [ "timers.target" ];
                timerConfig = {
                  OnCalendar = cfg.interval;
                  Unit = "gasTrack.service";
                  Persistent = true;
                };
              };
            };
          })
        ];
      };
    };
}
