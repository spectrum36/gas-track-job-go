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
          vendorHash = pkgs.lib.fakeHash;
          postInstall = "mv $out/bin/main $out/bin/gasTrack";
          meta.mainProgram = "gasTrack";
        };
      }); 
      nixosModules.default = { config, lib, pkgs, ... }: 
        let
          yaml = pkgs.formatYaml;
          sys = pkgs.stdenv.hostPlatform.system;
          cfg = config.services.default;
          cfgFile = yaml.generate "config.yaml" cfg.settings;
        in {
          options.services.default = {
            enable = lib.mkEnableOption "gasTrack";
            settings = lib.mkOption {
              type = yaml.type;
              default = {
                pubUrl = "http://127.0.0.1";
                privUrl = "http://127.0.0.1";
                alertUrl = "http://127.0.0.1";
                db = "/var/lib/gasTrack/gas.db";
                config = "/etc/gasTrack/config.yaml";
                debug = false;
              };
            };
          };
          config = lib.mkMerge [
            (lib.mkIf cfg.enable {
              environment.etc."gasTrack/config.yaml".source = cfgFile;
              systemd.services.gasTrack = {
                script = "${self.packages.${sys}.default}/bin/gasTrack";
                serviceConfig = {
                  Type = "oneshot";
                  User = "root";
                  RemainAfterExit = true;
                  StateDirectory = "gasTrack";
                };
              }; 
            })
          ];
        };
    };
}
