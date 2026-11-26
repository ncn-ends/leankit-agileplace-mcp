{
  description = "leankit-agileplace-mcp dev shell";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs =
    { nixpkgs, ... }:
    let
      forAll =
        f: nixpkgs.lib.genAttrs [ "x86_64-linux" "aarch64-linux" ] (s: f nixpkgs.legacyPackages.${s});
    in
    {
      devShells = forAll (pkgs: {
        default = pkgs.mkShell {
          packages = with pkgs; [
            go
            # go language server for IDEs
            gopls
            # helpful go tools
            gotools
            # go debugger
            delve
            # cli json processor, used for development testing
            jq
            # llvm-lipo used to to build universal macOS binary
            llvm
          ];
        };
      });
    };
}
