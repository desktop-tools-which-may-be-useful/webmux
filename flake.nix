{
  description = "WebMux with the audited downstream ACP and hybrid-session overlay";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs =
    {
      self,
      nixpkgs,
      flake-utils,
    }:
    let
      module =
        {
          config,
          lib,
          pkgs,
          ...
        }:
        import ./nix/nixos-module.nix {
          inherit config lib pkgs;
          webmuxPackage = self.packages.${pkgs.stdenv.hostPlatform.system}.webmux-acp;
        };
    in
    flake-utils.lib.eachDefaultSystem (
      system:
      let
        pkgs = import nixpkgs { inherit system; };
      in
      {
        packages.webmux-acp = pkgs.callPackage ./nix/webmux-acp.nix {
          webmuxSource = self;
        };
        packages.default = self.packages.${system}.webmux-acp;
        checks.webmux-acp = self.packages.${system}.webmux-acp;
      }
    )
    // {
      nixosModules.default = module;
      nixosModules.webmux = module;
    };
}
