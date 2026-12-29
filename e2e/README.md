# E2E (Playwright)

Pré-requisito: API e Postgres no ar e a web servida (`pnpm dev`, ou outra porta com `E2E_WEB_URL`/`E2E_API_URL`).

```
cd e2e
npx playwright test                       # desktop (todas as specs) + toque (só as mobile-*.spec.ts)
npx playwright test --project=desktop     # só o desktop, como sempre foi
npx playwright test tests/mobile-navegacao.spec.ts --project=celular --project=tablet-retrato --project=tablet-paisagem
```

Limites de tempo (TEST-88): o `test.setTimeout` de cada spec vem de `TEMPO` (`tests/helpers/tempos.ts`: `fluxo` 120 s, `medio` 150 s, `fluxoLongo` 180 s, `fluxoMuitoLongo` 240 s, `varredura` 300 s e `TEMPO.outro(ms)` para o valor raro). Em máquina lenta, `E2E_TEMPO_FATOR=2 npx playwright test …` dobra todos (inclusive o padrão de 60 s do `playwright.config.ts`); sem a variável (fator 1) nada muda. Número escrito em `test.setTimeout(...)` reprova a regra `tempos` do corredor `check-specs-roteiros`.

Tipos dos specs (TEST-39): `pnpm --filter @nitrous/e2e typecheck` (ou `cd e2e && npx tsc --noEmit`); o Playwright transpila sem conferir tipos, então erro de tipo só aparece aqui. `import("/src/…")` dentro de `page.evaluate` usa os tipos reais de `apps/web/src` (mapa em `e2e/tsconfig.json`).

## E2E da CI local por perfil, com retomada (TEST-131)
O `scripts/ci-local.sh` roda o E2E um perfil por vez (`scripts/e2e-fatias.sh`; a lista de perfis vem do `playwright.config.ts`). Cada perfil grava o relatório JSON e, se terminar com código 0, o marcador `.ok` em `~/nitrous-cache/ci-estado/<nome>-<commit>/` (fora de `e2e/test-results`, que o Playwright apaga). A chave leva o commit (e a árvore suja e os `CI_LOCAL_E2E_ARGS`, se houver): uma retomada nunca mistura código diferente.
- Máquina travou ou a CI morreu: rode de novo com o **mesmo nome** e `CI_LOCAL_RETOMAR=1`. Perfis verdes são pulados; o que falhou ou foi interrompido roda **inteiro** de novo (não usamos `--last-failed`: uma execução interrompida não lista os testes que nem chegaram a rodar). Sem a variável, parte do zero.
- Um perfil que falha não para os outros: no fim há o resumo por perfil (passou, falhou, instável, pulado), a lista dos testes que falharam e o código de saída da CI. `e2e/test-results/relatorio.json` junta os relatórios (é o que `scripts/check-e2e-puladas.mjs` lê). Como o Playwright apaga `e2e/test-results` a cada perfil, os traces, as capturas e o relatório HTML de um perfil que falhou ficam em `~/nitrous-cache/ci-estado/<nome>-<commit>/artefatos-<perfil>/`. Com `CI_LOCAL_E2E_ARGS` sem `--project` (um spec, por exemplo) vai também `--pass-with-no-tests`, porque o perfil que não tem o spec não pode reprovar; se nenhum perfil rodar teste algum, o resumo reprova.
- `CI_LOCAL_E2E_ARGS` vale como sempre: com `--project` nele, roda uma fatia só; sem `--project`, os argumentos (um spec, `--grep`) vão em cada perfil. `CI_LOCAL_E2E_CMD` troca o comando do Playwright (usado só no teste `scripts/testes/e2e-fatias.test.mjs`).
- O estado é apagado quando a CI fica verde; rodadas com mais de 7 dias são podadas.

## Rede instável (I-19)
`net::ERR_NETWORK_CHANGED` (tela em branco) aparece quando o host muda de interface de rede (Docker de outro agente). `rede-retry.ts` (importado pelo `playwright.config.ts`) recarrega a página só nesse erro, para documento, script e CSS; um script que falha depois de um clique ou tecla no documento não recarrega (a recarga apagaria o que o teste preencheu; o app recupera o chunk sozinho). `E2E_SEM_RETRY_REDE=1` desliga. A `ci-local.sh` serve o E2E pelo build de produção (`vite preview`); só o `lx00a-armazem.spec.ts` usa o Vite dev, via `E2E_DEV_URL`.

## Perfis de toque (M-02)
| Projeto | Janela | Detecção esperada |
|---|---|---|
| `desktop` | 1280×720, mouse | `html[data-ui="desktop"]` |
| `celular` | 390×844, `hasTouch`, `isMobile` | `celular` |
| `tablet-retrato` | 820×1180, `hasTouch`, `isMobile` | `tablet` |
| `tablet-paisagem` | 1180×820, `hasTouch`, `isMobile` | `tablet` |
| `celular-pequeno` | 360×740, `hasTouch`, `isMobile` | `celular` |
| `tablet-1024` | 1024×768, `hasTouch` (sem `isMobile`) | `tablet` |

- Só as specs `mobile-*.spec.ts` rodam nos perfis de toque (`testMatch` em `playwright.config.ts`); as demais ficam no `desktop`, sem mudança. O conjunto de toque cresce com cada tarefa M-xx.
- Para testar um perfil de toque, abra o contexto com as opções do projeto (`testInfo.project.use`) e use `tap()` em vez de `hover()`.
- Verificador de layout: `tests/helpers/layout.ts` (`verificaLayout(page)`) falha se a página rolar na horizontal, se houver elemento interativo visível fora da tela (fora de contêiner que rola, como `.table-wrap`) ou alvo de toque da navegação (`.top`, `.gv`) menor que 44 px.
