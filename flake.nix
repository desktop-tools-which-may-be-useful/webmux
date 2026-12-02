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
    );
}
