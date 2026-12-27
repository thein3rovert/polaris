{
  description = "Polaris — minimal self-hosted Go personal web apps with Ardoise design system";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs";

  outputs =
    { self, nixpkgs }:
    let
      supportedSystems = [
        "x86_64-linux"
        "aarch64-linux"
        "x86_64-darwin"
        "aarch64-darwin"
      ];
      forAllSystems =
        f:
        nixpkgs.lib.genAttrs supportedSystems (
          system:
          f {
            pkgs = import nixpkgs { inherit system; };
          }
        );
    in
    {
      devShells = forAllSystems (
        { pkgs }:
        {
          default = pkgs.mkShell {
            GOTOOLCHAIN = "local";
            packages = with pkgs; [
              go
              templ
              air
              gnumake
              podman-compose
            ];
            shellHook = ''
              echo "----------------------------------------------"
              echo "Welcome to Polaris Go Dev Shell!"
              echo "Go: $(go version)"
              echo "templ: $(templ version)"
              echo "----------------------------------------------"
            '';
          };
        }
      );
    };
}
