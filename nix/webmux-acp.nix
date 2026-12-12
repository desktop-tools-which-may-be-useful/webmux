{
  lib,
  stdenv,
  fetchPnpmDeps,
  git,
  python3,
  pnpm_12,
  pnpmConfigHook,
  nodejs_26,
  buildGo127Module,
  versionCheckHook,
  webmuxSource ? ../.,
  webPnpmDepsHash ? "sha256-jeufMwHqygtsf2FdXQIN/okE2lyVjS+EjYy+2fxXGv4=",
}:

let
  version = "0.21.2-unstable-2026-12-13";
  src = webmuxSource;

  webPnpmDeps = fetchPnpmDeps {
    pname = "webmux-web";
    inherit version src;
    sourceRoot = "source/web";
    pnpm = pnpm_12;
    fetcherVersion = 4;
    hash = webPnpmDepsHash;
  };

  frontendDist = stdenv.mkDerivation {
    pname = "webmux-web-dist";
    inherit version src;
    sourceRoot = "source/web";
    __structuredAttrs = true;
    strictDeps = true;
    pnpmDeps = webPnpmDeps;
    nativeBuildInputs = [
      nodejs_26
      pnpm_12
      pnpmConfigHook
    ];
    buildPhase = ''
      runHook preBuild
      # Upstream aliases the `vite` catalog entry to @voidzero-dev/vite-plus-core
      # (no `vite` binary); the CLI is `vp`, which is what `vp build` runs.
      pnpm exec vp build
      runHook postBuild
    '';
    installPhase = ''
      runHook preInstall
      mkdir -p $out
      cp dist/embed.zip $out/
      runHook postInstall
    '';
  };
in
buildGo127Module (finalAttrs: {
  pname = "webmux-acp";
  inherit version src;
  __structuredAttrs = true;
  strictDeps = true;
  vendorHash = "sha256-Gh4fiV4BFJdxA3JCO8MKUHdadYAL9SdTULHTpe5VlaQ=";

  subPackages = [ "cmd/webmux" ];

  preBuild = ''
    mkdir -p web/dist
    cp ${frontendDist}/embed.zip web/dist/embed.zip
  '';

  ldflags = [
    "-s"
    "-w"
    "-X main.version=${finalAttrs.version}"
  ];

  # CLI tests shell out to `git` (worktree / workspace tests). The build
  # sandbox has no git on PATH, so `go test ./...` fails without it.
  # pty-sidecar integration tests also shell out to `python3` with no skip
  # guard; without it the inline probes never write their result files.
  nativeCheckInputs = [ git python3 ];

  nativeInstallCheckInputs = [ versionCheckHook ];
  doInstallCheck = true;
  versionCheckProgramArg = "--version";

  doCheck = true;
  checkPhase = ''
    runHook preCheck
    go test -race ./cmd/webmux
    go test -race ./cmd/baseline -skip '^TestFixtureIsolatesAPIGitAndRestoresEnvironment$'
    go test -race ./internal/agentprofile/... ./internal/launch
    go test -race ./internal/service -run '^(TestEnvironmentCapturesOnlySupportedVariables|TestExternalAgentsEnvironmentRoundTripsServiceDefinitions)$' -count=1
    go test -race ./internal/hybrid -run '^TestSelectDeclaredAgentProcess$' -count=20
    go test -race ./internal/hybrid -run '^TestDeclaredAgentOverForeignSignal$' -count=1
    go test -race ./internal/hybrid -run '^(TestCheckCreate|TestCodexConnectorMissing|TestCreateACPFailureRemovesSessionAndReturnsStderr|TestStartFailurePreservesCause)$' -count=1
    go test -race ./internal/hybrid -run '^(TestTurnWithBackgroundCommandIsDoneOnlyAfterItEnds|TestTurnWithStartedBackgroundCommandIsDoneOnlyAfterItEnds|TestBackgroundWatchStoppedByNewTurnOrSwitch)$' -count=1
    go test -race ./internal/clicmd -run '^TestViewChangeAnswersPausedSwitch$' -count=1
    go test -race ./internal/session -run '^TestAttentionPolicyModesAndSources$' -count=1
    go test -race ./internal/hybrid -run '^(TestTurnUncertain|TestSwitchAwaitingChoice|TestSwitchUnknownTurnState|TestSwitchUnknownTurnStateLegacyClient|TestSwitchChoiceFirstAnswerWins|TestSwitchChoiceRacesIdle)$' -count=1
    go test -race ./internal/hybrid -run '^(TestRecordHistory.*|TestDefaultMCPDoesNotRequireHistory)$' -count=1
    go test -race ./internal/historyimport ./internal/agent/acp/history ./internal/hybridhistory -count=1
    go test -race ./downstream -count=1
    go test -race ./cmd/internal/assemble -run '^TestSessionOptionsEmptyAgentSelection$'
    go test -race ./internal/api -run '^(TestP2PEndpointsSecurityAndValidation|TestLocalSessionProcessCannotControlP2P|TestP2PRPCAuthAndRouting|TestP2PRPCUsesInjectedRegistryLikeHTTP|TestOneInjectedRegistryServesLaunchAPIAndHybrid|TestViewTurnChoiceCapability)$' -count=1
    go test ./internal/archtest ./internal/docguard
    runHook postCheck
  '';

  meta = {
    changelog = "https://github.com/desktop-tools-which-may-be-useful/webmux";
    description = "WebMux with audited downstream ACP and hybrid-session fixes";
    homepage = "https://github.com/mzdluo123/webmux";
    license = lib.licenses.mit;
    mainProgram = "webmux";
    platforms = lib.platforms.unix;
  };
})
