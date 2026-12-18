# Requirements-to-tests matrix (phases 2, 3 and 5)

Each row links a settled decision to the tests that check it. Existing test names come from the repo as it stood at `4eccbc4`. A row marked **not written** names the ticket that will write its test. Statuses:

- **exists**: a current test covers the decision.
- **partial**: a current test covers part of it, or covers a nearby behaviour.
- **conflict**: a current test asserts the opposite of the decision. The ticket that changes the behaviour must replace the test.
- **not written**: no test yet.

## 0008: configuration state ownership

| Decision (source) | Tests | Status | Owner ticket |
|---|---|---|---|
| Three tiers, one owner per field (`0008`) | none yet | not written | P2-1 |
| Env over file over default (`0008` Q4) | `TestLoadConfig_EnvOverrides`, `TestLoadConfig_EnvOverrideErrors`, `TestParityFixtureEnvOverrides` | exists | P2-1 (keep) |
| Literal TOML tokens load with a warning; existing env token names still work (`0008`) | `TestLoadConfig_LegacyAPIKeyEnvWins` (env names); warning not tested | partial | P2-1 |
| Secret values never exported (`0008` Q3) | `TestExportConfigRedactsSecrets`, `TestGetConfigMasksSecrets`, `TestParityFixtureEffectiveSettings` (redaction) | exists | P2-3 (keep) |
| Named roots: relative directory under `podcast_root`, traversal rejected (`0008` Q9) | `TestAudiobookshelfDirectories`, `TestLoadConfig_Audiobookshelf`; traversal case not tested | partial | P2-1 |
| Hook commands come from a deployment allow-list (`0008`) | `TestEveryAllowedHookCanBeChosen`, `TestHooksOffTheAllowListAreRefused`, `TestFileHooksMayNameOrWriteCommands`, `TestServedSchemaLimitsHookNamesToTheAllowList`; `feed-config_test.js` "every allowed hook can be chosen, and nothing else" | exists | P6-6 (done) |
| Import keeps explicit false, zero, and empty with presence (`0008` Q5) | none; `TestParityFixtureEffectiveSettings` records effective values, not presence | not written | P2-3 |
| Export writes canonical keys; unchanged feed exported verbatim (`0008` Q5) | `TestConfigStoreRenderAndParse` (TOML only) | partial | P2-3 |
| Later file edits to feeds are ignored, with a warning (`0008` Q6) | `TestConfigReloaderAppliesStoreFeedsAndFileTokens`, `TestWatchConfigFileReloadsDeploymentSettings`, `TestFirstStartImportsTheGlobalManagementSettings` | exists | P4-7 (done) |
| TOML seeds the store once; an existing installation keeps its feeds (`0008` Q6) | `TestFirstStartKeepsAnExistingInstallationsFeeds`, `TestImportRunsOnce` | exists | P4-7 (done) |
| Only a previewed re-import applies file changes; it never removes a feed, and the settings editor refuses to remove or rename one (`0008` Q6, `0017`, `0018`) | `TestRunReimportPreviewsThenAppliesAndNeverRemovesAFeed`, `TestReimportPreviewsThenApplies`, `TestReimportWithoutRemovalsKeepsFeedsAndChecksSettingsRevision`, `TestReimportRefusesAFeedChangedSinceThePreview` | exists | P4-7 (done), P6-7 (done), P7-5 (done) |
| Deployment settings read-only in the UI (`0008` Q2) | `TestConfigStoreRefusesDeploymentEdits`, `TestConfigStoreParseImportsOnlyAddAndUpdate` | exists | P4-7 (done) |
| Global cleanup and downloader timeout are management settings (`0008` Q7) | `TestImportCarriesTheGlobalManagementSettings`, `TestConfigStoreSaveWritesFeedsToTheStore`, `TestReimportPreviewsAndAppliesTheGlobalManagementSettings` | exists | P4-7 (done) |

## 0009: launch authentication

| Decision (source) | Tests | Status | Owner ticket |
|---|---|---|---|
| Local accounts and OIDC at launch (`0009` Q1) | `TestSessionSignInLetsAnAdministratorIn`, `TestOIDCSignInGivesAnAdministratorASession`, `TestKeycloakSignInWithAValidToken` | exists (admin only; listener sign-in comes with the listener UI) | P3-3 (done) |
| Recovery administrator works while the identity provider is down (`0009` Q4) | `TestEnsureRecoveryAdminFromPasswordHash`, `TestRecoveryAdminCanSignIn` | exists | P3-2 (done) |
| The recovery administrator follows `admin.password_hash` until its first password change, so setup's password works on the sign-in page after a restart (ADR 0001) | `TestSetupPasswordWorksOnTheSignInPageAfterRestart`, `TestAccountPagePasswordSurvivesRestart`, `TestEnsureRecoveryAdminFollowsTheConfiguredHash`, `TestEnsureRecoveryAdminKeepsAPasswordChangedInTheStore`, `TestMigrationKeepsChangedRecoveryPasswords` | exists | P4-9 (done) |
| Installation-wide roles; no matching group means no role (`0009` Q7, Q5) | `TestAuthorize`, `TestRoleForGroups` | exists | P2-5 (done); P3-3 uses them |
| Group mapping in deployment config, read-only in the UI (`0009` Q5) | `TestLoadConfigReadsGroupMapping`, `TestGroupMappingIsDeploymentOwned`, `TestGroupMappingIsReadOnly` | exists | P3-6 (done) |
| Cookies `Secure`, `HttpOnly`, `SameSite=Strict`; 30-minute idle, 12-hour absolute (`0009` Q3) | `TestStartSetsAStrictSecureCookie`, `TestIdleSessionExpiresAndCannotWrite`, `TestActiveSessionStillEndsAfterTwelveHours` | exists | P3-1 (done) |
| Login rate limiting per account and per address (`0009` Q3) | `TestFiveFailuresLockTheAccountForFifteenMinutes`, `TestTwentyAttemptsPerAddress`, `TestPasswordAuthLockout`, `TestPasswordAuthAddressLimit` | exists | P3-1 (done) |
| Basic auth kept for scripts, retired from the UI (`0009` Q2) | `TestPasswordAuth`, `TestBasicAuthStillWorksAlongsideSessions`, `TestBrowserWithoutCredentialsIsSentToSignIn`, `TestSignInPageIsPublic`; the notice shown only without a session was checked in a browser, not by a test | exists | P3-6 (done) |
| Trusted-proxy mode kept (`0009` Q2) | `TestProxyAuth`, `TestProxyAuthCustomHeader` | exists | keep |
| `X-Podsync-Admin` required on writes (`0009` Q3) | `TestRequireSameOrigin`, `TestAuthenticationFailuresAreTyped`, `TestSessionSignInNeedsTheCSRFHeader` | exists | P3-4 (done) |
| Each session records its audience; the other server refuses it (`0015`, carried into phase 3 by `PLAN.md`) | `TestSessionForTheOtherAudienceIsRefused` | exists | P3-1 (done) |

## 0011: management database

| Decision (source) | Tests | Status | Owner ticket |
|---|---|---|---|
| SQLite through the pure-Go `modernc` driver, management state only (`0011`) | `TestOpenAppliesDurablePragmas` | exists | P2-2 (done) |
| Write-durability gate on Linux, Windows, macOS, and arm (`0011`) | `TestDurabilityCommittedWritesSurviveKill`, `TestDurabilityConcurrentWriters` | exists; passed on Linux, Linux arm64, Windows; macOS accepted unproven | P2-2 (done) |
| Outbox with startup reconciliation (`0011` Q2) | `TestReconcileFinishesWriteInterruptedByCrash` and the other `TestReconcile*` tests | exists | P2-2 (done) |
| Versioned migrations; backup before each; refuse newer schema (`0011` Q5) | `TestMigrateBacksUpBeforeEachMigration`, `TestOpenRefusesNewerSchema`, `TestMigrateFailureRollsBackThatMigration` | exists | P2-2 (done) |
| Episodes stay in Badger (`0011` Q1) | `TestLoadBadgerConfig`, `TestDefaultDatabasePath` | exists | keep |

## 0012: frontend stack

| Decision (source) | Tests | Status | Owner ticket |
|---|---|---|---|
| No build step; Node only for unit tests (`0012`) | `services/admin/ui/clipeditor_test.js`, `services/admin/ui/editor_test.js` | exists | keep |
| Security headers and CSP (`0012`, constraints from `0006`) | `TestUIAndSecurityHeaders` | exists | keep |

## 0013: phase 3 access control

| Decision (source) | Tests | Status | Owner ticket |
|---|---|---|---|
| Feed XML, OPML, enclosure, and artwork reads are public (`0013`) | `TestPublicReadsAreTheSameForEveryone`, `TestHealthIsPublic` | exists | P3-4 (done) |
| Changes need sign-in; personal reads need sign-in (`0013`) | `TestEveryAdminRouteIsAuthorized` (every admin route, walked from the router), `TestAppNeedsAnAdministrator` (every `/app/` path, the Publishing Studio's included, answers `403` to a listener) | exists for the admin server; listener personal routes come in phase 4 | P3-4 (done) |
| No subscriber credentials (`0013`) | `TestNoCredentialOrPersonalRoutes` | exists | P3-4 (done) |
| Enclosures redirect to a short-lived presigned S3 URL (`0013`) | `TestPodsyncModeRedirectsEpisodesToSignedURLs`, `TestEpisodesRedirectToSignedURLs`, `TestRealS3SignedEpisodeURLIsCheckedByTheServer` (opt-in) | exists, in the opt-in `serve = "podsync"` mode | P3-5 (done) |
| Startup warns if the bucket is public (`0013`) | `TestProbePublic`, `TestWarnIfBucketIsPublic`, `TestRealS3ProbeTellsPrivateFromPublic` (opt-in) | exists, in `serve = "podsync"` mode | P3-5 (done) |
| `private_feed` changes indexing only, never access (`0013`) | `TestRenderXMLMatchesPrivateChannelGolden`, `TestPrivateFeedNeedsNoSignIn` | exists | P3-4 (done) |

## 0014: phase 3 details

| Decision (source) | Tests | Status | Owner ticket |
|---|---|---|---|
| OIDC verifier is `go-oidc/v3` with `x/oauth2` (`0014`) | `TestEveryWrongTokenIsRejected`, `TestKeycloakTokenFailsForTheWrongAudienceIssuerOrSignature` (opt-in, real Keycloak) | exists | P3-3 (done) |
| Local login: 5 failures per account and 20 per address in 15 minutes (`0014`) | `TestFiveFailuresLockTheAccountForFifteenMinutes`, `TestTwentyAttemptsPerAddress`, `TestPasswordAuthLockout`, `TestPasswordAuthAddressLimit` | exists | P3-1 (done) |
| Forwarded address only from `admin.trusted_proxies` (`0014`) | `TestClientAddressTrustsForwardedOnlyFromTrustedProxies`, `TestPasswordAuthTrustsForwardedAddressOnlyFromTrustedProxies` | exists | P3-1 (done) |

## 0016: phase 5 decisions

| Decision (source) | Tests | Status | Owner ticket |
|---|---|---|---|
| Decision Trace combines episode history in chronological order | `TestEpisodeTraceOrdersEveryRecordOldestFirst`, `TestEpisodeTraceKeepsTheNewestEntries` | exists | P5-6 (done) |
| Recovery previews first and changes only one episode; stale previews are refused | `TestApplyingARecoveryChangesOnlyThatEpisode`, `TestRecoveryNeedsAFreshPreviewToken`, `TestRecoveryDoesNotBypassProviderAccessChecks` | exists | P5-6 (done) |
| Profiles are copied into a feed on attach; a profile edit does not change a feed that copied it (`0016`) | `TestProfileCopyIsPreviewedAndLaterProfileEditsLeaveTheFeedAlone`, `TestFeedProfileIsProvenanceThatFollowsTheProfile` | exists | P5-5c (done) |
| Updating a feed from its profile is explicit, with a preview, and a stale preview is refused (`0016`) | `TestProfileCopyRefusesAStalePreview`, `a stale preview is refused and says to preview again; nothing is reloaded` (`services/webui/feed-config_test.js`) | exists | P5-5c (done) |
| Profiles are administrator-only (`0016`, `0013`) | `TestProfilesAreForAdministratorsOnly`, `TestEveryAdminRouteIsAuthorized` | exists | P5-5c (done) |

## 0017: phase 6 decisions

| Decision (source) | Tests | Status | Owner ticket |
|---|---|---|---|
| Protected episodes survive cleanup; unprotect restores normal cleanup | `TestProtectedEpisodeSurvivesCleanupUntilUnprotected`, `TestCleanupDoesNotRemoveMediaWhenProtectionCannotBeRead` | exists | P6-2 (done) |
| Unpublish is reversible and retains episode history | `TestUnpublishSurvivesSyncAndCleanupAndUndoRetainsHistory`, `TestEpisodePolicyAndHistoryPersistTogether` | exists | P6-2 (done) |
| Publication snapshots survive restart and expire at the retention boundary; rebuilds target one feed | `TestPublicationSnapshotsSurviveRestartAndExpireAtRetentionBoundary`, `TestTargetedPublicationRebuildSnapshotsOnlyTheChosenFeed` | exists | P6-3 (done) |
| Probes require an allowed origin and explicit permission for private destinations, including redirects and DNS changes | `TestProbeRequiresOriginAndPrivateAddressPermission`, `TestProbeRechecksDNSAtEveryConnection`, `TestProbeRedirectsCannotEscapeOriginOrIPPolicy` | exists | P6-3 (done) |
| Storage migration resumes, verifies copies and retains its source | `TestMigrationResumesFromDurableCheckpointsWithoutRemovingSource`, `TestMigrationRefusesUnrelatedDestinationCollision`, `TestRealS3StorageMigrationVerifiesThenSwitchesAndKeepsSource` (opt-in) | exists | P6-4 (done) |
| Cleanup preview changes no media and honors protection | `TestCleanupPreviewMatchesRetentionAndWritesNothing` | exists | P6-4 (done) |
| Storage cleanup deletes exactly its dry-run plan, only with the plan's token and the feed ID typed (`0017`) | `TestArchiveCleanupDeletesOnlyTheAcceptedPlan`, `TestStorageCleanupRunsOnlyThroughItsPlanAndTheTypedFeedID`, `TestConcurrentCleanupsOfOnePlanRunOnce`, `TestStorageCleanupIsForAdministratorsOnly`; `media-archive_test.js` "cleanup shows its dry-run plan and deletes only after the feed ID is typed exactly" | exists | P6-7 (done) |
| Backups hold the management store, import records and a media checksum manifest, encrypted to an operator key held outside the store; only that key decrypts them | `TestBackupRoundTripsThroughRehearsal`, `TestBackupDecryptsOnlyWithOperatorKey`, `TestConfigValidation` | exists | P6-5 (done) |
| Restores rehearse in a separate directory, verify checksums and schema, and apply only after the rehearsal passes | `TestRehearsalRefusesSchemaMismatch`, `TestRehearsalRefusesChecksumMismatch`, `TestRehearsalAuthenticatesTheWholeStream`, `TestRestoreAppliesOnlyAfterAPassingRehearsal` | exists | P6-5 (done), P6-7 (done) |
| A restore runs only behind its dry-run plan and the typed phrase, never while an operation runs, and with the store closed only for the swap (`0017`) | `TestRestorePlanComesFromAPassingRehearsal`, `TestRestoreRefusesWithoutItsPlanAndTypedPhrase`, `TestRestoreRefusesWhileAnyOperationRuns`, `TestEveryRequestWaitsWhileTheStoreIsClosedForRestore`, `TestConcurrentRestoresRunOnce`, `TestRestoreSwapsTheOpenStore`, `TestRunningVaultRestoresUnderTheOpenStoreAndReloads`, `TestReplaceSwapsTheDatabaseWhileItIsClosed`, `TestReplaceRacesWithReaders`, `TestStartAloneWaitsForEveryOperationToFinish`; `recovery-vault_test.js` | exists | P6-7 (done) |
| Every destructive action refuses without its plan's token and exact typed text, and a stale token is a 409; consequential actions need the confirm flag and a token (`0017`) | `TestTypedSealNeedsTheTokenAndTheExactText`, `TestAChangedPlanMakesTheTokenStale`, `TestPlainSealNeedsTheConfirmFlag`, `TestEngineRoomChangesNeedThePlainConfirmation`, `TestPublicationComparisonAndRestrictedProbeAPI` | exists | P6-7 (done) |
| A corrupted backup fails in the rehearsal and live data is unchanged | `TestCorruptedBackupFailsRehearsalAndLiveDataIsUnchanged`, `TestRunRecoveryBacksUpThenRehearses` | exists | P6-5 (done) |
| A restore with less than twice the backup's size free is refused with a typed error stating the space needed (`0020`) | `TestRestoreNeedsTwiceTheBackupSizeFree`, `TestDiskFreeMeasuresTheVaultFilesystem`, `TestRehearsalWithoutTwiceTheBackupSizeIsATypedRefusal` | exists | P6-5 (done) |
| The last three downloader binaries are kept; a pinned one is never pruned or replaced (`0017`) | `TestSelfUpdateKeepsTheThreeNewest`, `TestPinnedVersionIsNeverPrunedOrReplaced`, `TestPinDuringADownloadWins`, `TestUpdatesRaceRollbacksAndPins` | exists | P6-6 (done) |
| Rollback switches the running binary, records it, and refuses a missing binary (`0017`) | `TestRollbackSwitchesTheBinaryAndRecordsIt`, `TestRollbackToAMissingBinaryIsRefused`, `TestEngineRoomRollbackPinAndUnpin`, `TestEngineRoomRefusesAMissingBinary`, `TestUseBinaryDoesNotWaitForDownloads` | exists | P6-6 (done) |
| Self-update is off by default and fetches nothing until an administrator enables it (`0017`) | `TestSelfUpdateOffFetchesNothing`, `TestSelfUpdateIsOffForANewInstall`, `TestSelfUpdateStaysOffAfterUpgradeUntilAnAdministratorEnablesIt`, `TestUpgradeKeepsSettingsAndRunsTheDeploymentBinary` | exists | P6-6 (done) |

## Conflicts to resolve

- **Resolved in P4-7:** `TestConfigReloaderAppliesFeedsAndTokens` and `TestWatchConfigFile` expected file edits to feed configuration to take effect. They are replaced by `TestConfigReloaderAppliesStoreFeedsAndFileTokens`, `TestWatchConfigFileReloadsDeploymentSettings` and `TestWatchConfigFileSettles`.
- **Resolved in P3-1:** the old limiter (10 failures per 5 minutes, per address, no per-account limit) is replaced by `pkg/loginlimit` with the `0014` limits. `TestFailureLimiterWindow` was removed with the old limiter, and `TestPasswordAuthLockout` now expects the account to lock from every address.

## Not covered by any ticket yet

Nothing in phases 2 and 3 is left unowned. Every row above names an owner.

## 0018: phase 7 decisions

| Decision (source) | Tests | Status | Owner ticket |
|---|---|---|---|
| Events use a fixed catalogue and durable outbox pointer (`0018`) | `TestSignalEmissionMatchesFeedAndCommitsOutbox`, `TestSignalRulesAPIRejectsExpressionsAndUnknownTypes` | exists | P7-1 (done) |
| Rules filter by feed and minimum severity without expressions (`0018`) | `TestFeedRuleCannotMatchOtherFeedOrGlobalEvent`, `TestSignalEmissionMatchesFeedAndCommitsOutbox` | exists | P7-1 (done) |
| Webhook delivery retries and records attempts (`0018`) | `TestWebhookRetryBackoffCapAndRestart`, `TestWebhookCrashAfterAcceptanceRetriesUnknownOutcome`, `TestWebhookClaimIsExclusiveAndRetentionHasExactBoundary`, `TestWorkerRecordsPrivateDestinationRefusal`, `TestWebhookPostChecksEveryAttemptAndNeverRedirects` | exists | P7-2 (done) |
| Actionable events group by feed and type within a configurable one-hour window; success resolves failures (`0018`, `0020`) | `TestIncidentGroupingAndResolution`, `TestIncidentWindowBoundaryManualCloseAndOldResolution`, `TestIncidentSendsOneAlertAndSuccessResetsIt`, `TestIncidentAlertsWhenRuleAppearsAfterFirstFailure`, `TestConcurrentIncidentsSurviveRestart` | exists | P7-3 (done) |
| Retirement cancels queued updates, lets an active run finish, and retains the public feed; restore resumes without backfill (`0018`) | `TestFeedRetirementPersistsStateAndSignalTogether`, `TestRetirementOutboxFailureRollsBackFeedState`, `TestRetireWaitsForActiveRunBeforeRemovingSchedule`, `TestRetirementSkipsQueuedItemSentAfterRestore`, `TestRetirementCommitExcludesQueuedStartAndEnqueue`, `TestReloadKeepsEditedRetiredFeedUnscheduled`, `TestRetiredFeedKeepsItsPublishedAddress`, `TestRestoreAddsEditedScheduleWithoutInitialUpdate`, `TestRetiringLastFeedLeavesRuntimeAvailableWithoutSchedules`, `TestRetirementRequiresPlanAndReportsPartialSchedule` | exists | P7-4 (done) |
| Startup reconciles each feed's schedule and update gate with its stored state, records each correction as an event, and starts with every feed retired (`0018`) | `TestStartupReconcileRepairsInterruptedLifecycleChange`, `TestStartupReconcileAfterCleanStartRecordsNothing`, `TestStartupReconcileWarnsWhenEveryFeedIsRetired`, `TestEveryCatalogueTypeCanReachWebhook` | exists | P7-6 (done) |
| Permanent deletion needs a retired feed, a backup made after retirement (created first if missing), a dry-run plan and the typed feed ID; it removes only that feed, records `feed_deleted`, and a stop partway is finished by confirming again; a restore reconciles retirement state (`0018`, `0017`) | `TestFeedDeletionNeedsRetirementAndABackupMadeAfterIt`, `TestFeedDeletionFinishesAfterAStopBetweenTheCommitAndTheMediaRemoval`, `TestFeedDeletionFinishesAfterAStopBeforeTheFinalCommit`, `TestFeedDeletionWaitsForAnActiveUpdate`, `TestFeedDeletionRemovesOnlyThatRetiredFeed`, `TestFeedDeletionRollsBackWhenTheEventCannotBeWritten`, `TestEveryFeedTableIsClassified`, `TestDeleteFeedDataRemovesOnlyThatFeed`, `TestDeleteFeedDataFinishesAfterAStopPartway`, `TestFeedDeletionRunsOnlyThroughItsPlanAndTheTypedFeedID`, `TestFeedDeletionIsForAdministratorsOnly`, `TestFeedDeletionRefusals`, `TestFeedDeletionRefusesAChangedPlan`, `TestFeedDeletionReportsAStopPartwayAsAFailedOperation`, `TestFeedDeletionWaitsForRecoveryVaultOperations`, `TestRestoreIsRefusedOnceDeletionStarted`, `TestRunningVaultRestoreReconcilesTheSchedulerGate`; `sunset-desk_test.js` "a retired feed is deleted only through its plan and the typed feed ID" | exists | P7-5 (done) |

## 0019: phase 8 release gates

| Decision (source) | Tests | Status | Owner ticket |
|---|---|---|---|
| The 29 acceptance scenarios are mapped to tests, fixtures, and results (`0019`) | `docs/release/traceability.md`; P8-1 recorded 19 passed, 8 failed, 2 deferred on 2026-12-17; after P8-2/P8-3 deferrals moved to passed and the 2026-12-18 remediation of the eight failed scenarios, the table records 29 passed, 0 failed, 0 deferred | exists | P8-1 (done), P8-2 (done), P8-3 (done), P8-1 remediation (done) |
| Every workspace is browser-tested at 390, 768, 1024 and 1440 px with no horizontal scroll at 390 and no duplicated header (`0019`, `PLAN.md` 8.2) | `e2e/workspaces.spec.mjs` (route completeness against `ROUTES`, all 23 routes × 4 widths), `e2e/auth.setup.mjs`, `e2e/fixture/main.go`, `e2e/global-setup.mjs`; run recorded in `docs/release/browser-suite.md` | exists (94 Playwright tests passed) | P8-2 (done) |
| Every workspace and shared state passes axe-core with no WCAG 2.2 AA violations, and manual keyboard, screen-reader, contrast, reduced-motion and zoom checks are recorded per workspace (`0019`, `PLAN.md` 8.3) | `e2e/accessibility.spec.mjs` (route/state completeness, 23 routes × 4 widths, 16 states × 2 widths), `e2e/accessibility-review.spec.mjs` (keyboard, Chromium accessibility tree, reduced motion, reflow, dialogs), `docs/release/accessibility.md` | exists (222 Playwright tests passed; 0 axe violations; manual records complete) | P8-3 (done) |
| Each workspace is scored against every rubric criterion with screenshots and evidence, scores recorded as they are, threshold 90 (`0019`, `PLAN.md` 8.4) | `scripts/capture-design-score.mjs`, `docs/release/design-score/` (23 routes × 1440/390 screenshots and `measurements.json`), `docs/release/design-score.md` | exists (23 routes scored, all >=90; lowest 92.0; follow-up fixed Ledger skeleton and off-palette links) | P8-4 (done) |
| Migration and recovery paths run end to end on fixtures, with the rollback performed and recorded (`0019`) | `scripts/rehearsal.sh`, `docs/release/rehearsal.md`, `docs/release/rehearsal-2026-12-17.log` | exists (61 checks passed) | P8-6 (done) |
| EP-02 cleaned-episode recovery, TRACE-01 download/hook evidence, STORE-01 storage findings, BACK-02 restore isolation/rollback, HOOK-01 hook env policy, NOTIF-01 notification policy, RET-01 lifecycle states, RET-02 deletion guards (`0019`, P8-1 failed scenarios) | `TestCleanupThenRecoveryOfACleanedEpisodePreservesMetadataHistoryAndStableID`, `TestDownloadEvidenceIsHistoricalRedactedAndCorrelated`, `TestClassifyFindsMissingSharedProtectedStagedAndUnknownObjects`, `TestRestoreCutoverRollsBackAfterVerificationFailure`, `TestExecuteHook_WithholdsProcessSecretsAndKeepsSafePath`, `TestSaveSignalRuleRejectsConflictsAtomically`, `TestRestoreLandsPausedUnpublishedAndRepublishRestoresSavedOPML`, `TestFeedDeletionBlocksOnStorageFindings`; see `docs/release/traceability.md` for the full per-scenario list | exists (all remediated scenarios passed 2026-12-18) | P8-1 remediation (done) |
| Independent security review of phases 3 and 6: sign-in, sessions, route authorization, backups, probes and hooks; findings fixed and re-tested (`0019`) | `docs/release/security-review.md` (SEC-01..SEC-09 and R-01 resolved); `cmd/podsync/config_api_security_test.go`, `pkg/fs/local_security_test.go`, `services/web/security_test.go`, `pkg/feed/hooks_test.go`, `internal/logbuf/logbuf_test.go`, `pkg/mgmtstore/permissions_test.go`, `pkg/mgmtstore/sessions_test.go`, `services/admin/config_api_test.go`, `services/admin/logs_api_test.go` | exists (independent review; all findings re-tested and closed 2026-12-18) | P8-5 (done) |
| Release package: notes state provider calls were mocked; deployment and rollback instructions; approval record with owner, date and revision; complete limitations list; nothing deploys without the approval record (`0019`, `PLAN.md` 8.7) | `docs/release/README.md`, `docs/release/notes.md`, `docs/release/deployment.md`, `docs/release/rollback.md`, `docs/release/approval.md`, `docs/release/limitations.md`; `scripts/check-release-approval.sh` (fails while pending); `release-approval` job in `.github/workflows/release.yml` | exists (package complete; approval check fails as expected while pending) | P8-7 (open, awaiting owner approval) |
