#!/usr/bin/env bash
# CI local: a mesma bateria da .github/workflows/ci.yml, no nosso setup (Docker), para quando a CI do GitHub cai por
# infraestrutura (rede, DNS, espelho da Azure). Ver AGENTS.md §6. Roda a partir da raiz do worktree que será testado.
#   bash scripts/ci-local.sh [nome]        # nome curto da rodada (padrão: o branch), usado nos bancos, imagem e portas
# Precisa do Postgres e do Mailpit de dev no ar (docker compose -f deploy/compose.dev.yml up -d postgres mailpit).
# E2E por perfil (TEST-131): o E2E roda um perfil do Playwright de cada vez (scripts/e2e-fatias.sh), cada um com o relatório salvo
# em ~/nitrous-cache/ci-estado/<nome>-<commit>/ (fora de e2e/test-results). Se a máquina travar ou a CI morrer no meio, rode de novo com
# o mesmo nome e commit e CI_LOCAL_RETOMAR=1: os perfis verdes são pulados e só os que falharam ou foram interrompidos rodam
# (a pilha, o banco e a imagem são recriados; sem a variável, parte do zero). No fim sai um resumo por perfil e a lista dos testes
# que falharam, e e2e/test-results/relatorio.json junta todos (é o que o scripts/check-e2e-puladas.mjs lê).
# CI_LOCAL_E2E_ARGS="--project=desktop --project=celular" divide o E2E em partes (cada uma cabe no limite de 2 h dos agentes); com
# --project nos argumentos roda uma fatia só, como antes; sem --project, os argumentos (ex.: um spec) valem em cada perfil.
# Perfis do Playwright: 6 (desktop, celular, celular-pequeno, tablet-retrato, tablet-paisagem, tablet-1024; veja e2e/README.md).
# Um E2E inteiro nos 6 perfis pode passar de 2 h; divida em duas rodadas (mesmo commit, nomes diferentes):
#   CI_LOCAL_E2E_ARGS="--project=desktop --project=celular --project=celular-pequeno"   (computador + celulares)
#   CI_LOCAL_E2E_ARGS="--project=tablet-retrato --project=tablet-paisagem --project=tablet-1024"   (tablets)
# I-19: o E2E roda contra o build de produção (vite preview, porta PWA) e não contra o Vite de desenvolvimento: uma página precisa
# de poucas requisições em vez de centenas de módulos, o que quase elimina o `net::ERR_NETWORK_CHANGED` que o Chromium gera quando
# outro agente cria ou apaga rede/contêiner Docker no host. O Vite dev segue no ar só para o spec que importa /src/ (E2E_DEV_URL).
# CI_LOCAL_E2E_DEV=1 volta ao modo antigo (tudo contra o Vite dev). Veja e2e/rede-retry.ts (recarga só nesse erro).
# CI_LOCAL_PULAR_GO=1 pula a suíte Go, o -race fiscal e a cobertura (quando já rodaram à parte no mesmo commit).
# CI_LOCAL_PULAR_CHECAGENS_GO=1 pula as verificações estáticas (gofmt, vet, staticcheck, govulncheck).
# Sem mudança em api/ (nem na imagem de teste ou nos scripts Go) desde a base na origin/main, as etapas Go são puladas
# sozinhas: o backend é o mesmo de um commit da main, que já passou. CI_LOCAL_FORCAR_GO=1 roda mesmo assim.
# CI_LOCAL_PULAR_SEGURANCA=1 pula a etapa de segurança (Trivy nas dependências e na imagem, Gitleaks; scripts/seguranca.sh, SEG-02).
#   Os bancos do Trivy ficam no volume nitrous-trivy-cache (1ª vez baixa ~100 MB; depois só atualiza). Exceções aceitas: .trivyignore.yaml.
# Espelho público de testes (E2E em partes; ~/nitrous-cache/espelho-wf/e2e-partes.yml): as 23 partes não repetem a etapa 3/4 nem o build da imagem.
#   CI_LOCAL_SO_WEB=1 roda a etapa 3/4 e termina (job «preparo» do espelho, que também guarda apps/web/dist e apps/console/dist).
#   CI_LOCAL_PULAR_WEB=1 pula a etapa 3/4 e usa os dist já construídos (reprova se faltarem).
#   CI_LOCAL_API_IMAGEM_PRONTA=1 não constrói a imagem da API: usa a que já existe com o nome nitrous-ci-<nome>-api (docker load).
#   Sem essas variáveis nada muda.
# Etapas: verificações estáticas Go (scripts/go-checks.sh) → suíte Go inteira com cobertura informativa + go test -race
# nos pacotes fiscais → tsc + vite build + check-bundle → E2E inteiro numa pilha própria (API em contêiner + Vite).
# Não toca no nitrous-dev-api-1 nem na porta 5173. Apaga no fim o que criou. O E2E nunca fala com o GestãoClick de verdade
# (NITROUS_GESTAOCLICK_URL aponta para uma porta fechada: o teste da conexão da migração pela API falha na hora, I-21).
set -euo pipefail

NOME=${1:-$(git rev-parse --abbrev-ref HEAD | tr -c 'a-zA-Z0-9\n' '_' | tr 'A-Z' 'a-z' | cut -c1-24)}
API_PORTA=${CI_LOCAL_API_PORTA:-18190}
WEB_PORTA=${CI_LOCAL_WEB_PORTA:-5290}
ML_PORTA=${CI_LOCAL_ML_PORTA:-$((API_PORTA + 2000))}   # Mercado Livre falso (CV-06): a API fala com ele pela rede do Docker; o navegador do E2E, por esta porta
MAGALU_PORTA=${CI_LOCAL_MAGALU_PORTA:-$((API_PORTA + 2450))}   # Magalu falso (CON-05), do mesmo jeito (dentro de +2000..2499: pilhas a 500 de distância não colidem)
AMAZON_PORTA=${CI_LOCAL_AMAZON_PORTA:-$((API_PORTA + 2460))}   # Amazon falsa (CON-05b), do mesmo jeito
SHOPEE_PORTA=${CI_LOCAL_SHOPEE_PORTA:-$((API_PORTA + 2100))}   # Shopee falsa (CV-07), do mesmo jeito que o Mercado Livre falso
NUVEMSHOP_PORTA=${CI_LOCAL_NUVEMSHOP_PORTA:-$((API_PORTA + 2200))}   # Nuvemshop falsa (CON-04), do mesmo jeito
SHOPIFY_PORTA=${CI_LOCAL_SHOPIFY_PORTA:-$((API_PORTA + 2300))}   # Shopify falsa (CON-04b), do mesmo jeito
TRAY_PORTA=${CI_LOCAL_TRAY_PORTA:-$((API_PORTA + 2400))}   # Tray falsa (CON-04c), do mesmo jeito
PWA_PORTA=${CI_LOCAL_PWA_PORTA:-$((WEB_PORTA + 1))}   # (padrão 5291 com a web em 5290)
# vite preview do build de produção (o service worker só existe nele; mobile-campo-offline.spec.ts)
CONSOLE_PORTA=${CI_LOCAL_CONSOLE_PORTA:-$((WEB_PORTA + 2))}   # (padrão 5292 com a web em 5290; acompanha a web para duas pilhas não brigarem pela mesma porta)
# vite preview do console do dono (CD-00; apps/console)
DB_GO="nitrous_test_ci_${NOME}"
DB_E2E="nitrous_e2e_ci_${NOME}"
IMAGEM="nitrous-ci-${NOME//_/-}-api"
CONT="nitrous-ci-${NOME//_/-}-api"
CONT_ML="nitrous-ci-${NOME//_/-}-mlfake"
CONT_SHOPEE="nitrous-ci-${NOME//_/-}-shopeefake"
CONT_NUVEMSHOP="nitrous-ci-${NOME//_/-}-nuvemshopfake"
CONT_SHOPIFY="nitrous-ci-${NOME//_/-}-shopifyfake"
CONT_TRAY="nitrous-ci-${NOME//_/-}-trayfake"
CONT_MAGALU="nitrous-ci-${NOME//_/-}-magalufake"
CONT_AMAZON="nitrous-ci-${NOME//_/-}-amazonfake"
REDE=nitrous-dev_default
PSQL="docker exec -i nitrous-dev-postgres-1 psql -U nitrous -d postgres -q -v ON_ERROR_STOP=1"
COMMIT=$(git rev-parse --short HEAD)
COBERTURA=".cobertura-ci-${NOME}.out"   # perfil de cobertura da suíte Go (em api/; apagado no fim)
# Windows: os agentes exportam TEMP=E:/nitrous-cache/tmp (AGENTS.md §4). Linux: TMPDIR ou /tmp.
export TEMP=${TEMP:-${TMPDIR:-/tmp}} TMP=${TMP:-${TEMP:-${TMPDIR:-/tmp}}}
GO_JSON="$TEMP/go-test-ci-${NOME}.json"   # QUAL-31: saída `go test -json` da suíte Go (lida por scripts/check-go-puladas.mjs; apagada no fim)

VITE_PID=""
PREVIEW_PID=""
CONSOLE_PID=""
limpar() {
  [ -n "$CONSOLE_PID" ] && kill "$CONSOLE_PID" 2>/dev/null || true
  if [ -n "$PREVIEW_PID" ] && [ -e "/proc/$PREVIEW_PID/winpid" ]; then taskkill //PID "$(cat /proc/$PREVIEW_PID/winpid)" //T //F >/dev/null 2>&1 || true; fi
  [ -n "$PREVIEW_PID" ] && kill "$PREVIEW_PID" 2>/dev/null || true
  if [ -n "$VITE_PID" ] && [ -e "/proc/$VITE_PID/winpid" ]; then taskkill //PID "$(cat /proc/$VITE_PID/winpid)" //T //F >/dev/null 2>&1 || true; fi
  [ -n "$VITE_PID" ] && kill "$VITE_PID" 2>/dev/null || true
  docker rm -f "$CONT" "$CONT_ML" "$CONT_SHOPEE" "$CONT_MAGALU" "$CONT_AMAZON" "$CONT_NUVEMSHOP" "$CONT_SHOPIFY" "$CONT_TRAY" >/dev/null 2>&1 || true
  docker rmi "$IMAGEM" >/dev/null 2>&1 || true
  rm -f "api/$COBERTURA" "$GO_JSON"
  $PSQL -c "DROP DATABASE IF EXISTS $DB_GO WITH (FORCE)" -c "DROP DATABASE IF EXISTS $DB_E2E WITH (FORCE)" >/dev/null 2>&1 || true
}
trap limpar EXIT

etapa() { echo; echo "=== $* ($(date +%H:%M:%S))"; }

etapa "CI local de $COMMIT ($NOME)"
$PSQL -c "DROP DATABASE IF EXISTS $DB_GO WITH (FORCE)" -c "CREATE DATABASE $DB_GO"

git fetch -q origin main 2>/dev/null || true
GO_IGUAL=""
if [ -z "${CI_LOCAL_FORCAR_GO:-}" ] && git diff --quiet origin/main...HEAD -- api deploy/test-go.Dockerfile scripts/test-api.sh scripts/go-checks.sh; then
  GO_IGUAL="pulada: nada mudou em api/ desde $(git merge-base --short origin/main HEAD 2>/dev/null || git merge-base origin/main HEAD | cut -c1-8) da main (CI_LOCAL_FORCAR_GO=1 roda mesmo assim)"
fi

etapa "1/4 Go: gofmt, vet, staticcheck e govulncheck"
if [ -n "${CI_LOCAL_PULAR_CHECAGENS_GO:-}" ]; then echo "pulada (CI_LOCAL_PULAR_CHECAGENS_GO)"
elif [ -n "$GO_IGUAL" ]; then echo "$GO_IGUAL"
else
  bash scripts/go-checks.sh
  echo "--- fuzz curto dos leitores de dinheiro (TEST-07)"
  nice bash scripts/go-checks.sh fuzz
fi

etapa "2/4 suíte Go inteira (com cobertura informativa) e -race nos pacotes fiscais"
if [ -n "${CI_LOCAL_PULAR_GO:-}" ]; then echo "pulada (CI_LOCAL_PULAR_GO): a suíte Go deste commit já rodou à parte"
elif [ -n "$GO_IGUAL" ]; then echo "$GO_IGUAL"
else
  # QUAL-31: `-json` grava a saída inteira em $GO_JSON (via `go-test-guarda.sh`), o filtro devolve ao terminal o mesmo texto de antes,
  # preserva o código de saída do go test e, quando passa, reprova teste pulado por banco/xmllint ausente ou fora do teto.
  # Só roda quando a suíte rodou aqui: com CI_LOCAL_PULAR_GO ou sem mudança em api/ este ramo nem é lido.
  NITROUS_TEST_DB=$DB_GO bash scripts/go-test-guarda.sh --saida "$GO_JSON" -- \
    bash scripts/test-api.sh -timeout "${NITROUS_GO_TIMEOUT:-180m}" -coverprofile="$COBERTURA" -json ./...
  echo "--- cobertura por pacote"
  bash scripts/go-checks.sh cobertura "$COBERTURA" || echo "(resumo de cobertura indisponível; não reprova)"
  echo "--- go test -race (fiscal)"
  NITROUS_TEST_DB=$DB_GO bash scripts/go-checks.sh race
fi

etapa "3/4 web: tipos, build e tamanho"
if [ -n "${CI_LOCAL_PULAR_WEB:-}" ]; then
  [ -d apps/web/dist ] && [ -d apps/console/dist ] || { echo "ci-local: CI_LOCAL_PULAR_WEB exige apps/web/dist e apps/console/dist já construídos" >&2; exit 1; }
  echo "pulada (CI_LOCAL_PULAR_WEB): checagens e build da web já rodaram à parte neste commit"
else
# QUAL-06: todos os testes de node por glob (git ls-files); a guarda reprova teste fora dos padrões.
bash scripts/testes-node.sh
node scripts/check-artefatos.mjs   # REPO-01: sem test-results*/, playwright-report*/, dist/, *.log, trace.zip nem imagem > 1 MB versionados (exceções em scripts/check-artefatos.teto.json)
# Guarda de «em breve» e botão sem ação (QUAL-01): reprova texto novo fora de apps/web/em-breve.txt.
node scripts/em-breve.mjs
node scripts/check-css.mjs   # regra 6: sem gradiente/vidro, só transform/opacity (teto em scripts/check-css.teto.json)
# QUAL-08: lint dos ganchos do React (apps/web/eslint.config.js) com teto de exhaustive-deps e supressão só com motivo
# (teto em scripts/check-hooks.teto.json). Roda o ESLint uma vez; o `lint` de apps/web é o mesmo ESLint sem o teto.
node scripts/check-hooks.mjs
# QUAL-09: os pacotes compartilhados também passam no tsc (o `pnpm typecheck` da raiz roda os dois).
nice pnpm --filter @nitrous/api-client --filter @nitrous/numeros typecheck
(cd apps/web && npx tsc --noEmit && npx vite build >/dev/null)
# TEST-39: os specs do E2E também passam no tsc (o Playwright transpila sem conferir tipos).
(cd e2e && npx tsc --noEmit)
# BND-02: teto por chunk de rota; passar do teto reprova (QUAL-22 tirou o modo aviso). O mapa chunk → entrada vem do `vite build` acima.
git fetch -q origin main 2>/dev/null || true
BASE_REF=origin/main node scripts/check-bundle.mjs
node scripts/check-msgerro.mjs
node scripts/check-conflito-edicao.mjs   # DUP-214/216: a ação «Recarregar», a recarga do registro do conflito e o «Confira os campos destacados.» só por lib/versao-edicao.ts e lib/erro.ts (teto zero)
node scripts/check-decisao-texto.mjs   # ROB-64: a tela decide pelo código da regra (ehProblema), não pelo texto do erro (teto em scripts/check-decisao-texto.teto.json)
node scripts/check-teto-texto.mjs   # SEG-36: todo texto livre de entrada do OpenAPI commitado tem maxLength (teto em scripts/check-teto-texto.teto.json)
node scripts/check-linguagem.mjs   # LING-64: texto novo segue a linguagem corporativa de docs/DESIGN-UI.md §2 (teto em scripts/check-linguagem.teto.json, só desce)
node scripts/check-vezes.mjs   # linha de produto (DESIGN-UI §2): sem «×» entre quantidade e preço ou nome; só medida
node scripts/check-teto-listas.mjs   # SEG-37: toda lista de entrada do OpenAPI commitado tem maxItems (teto em scripts/check-teto-listas.teto.json)
node scripts/check-esquema-catalogo.mjs   # QUAL-48: campo novo (ou removido) em CampoItem/CampoVariacao/CampoEmbalagem sem subir o ESQUEMA_CATALOGO de lib/offline/catalogo.ts deixa o aparelho sem o campo (o delta só reenvia o que mudou); suba o número e acrescente a entrada N+1 em lib/offline/esquema-catalogo.json (sem teto)
node scripts/check-formatadores.mjs   # DUP-17: sem toLocale*String/Intl à mão nas telas (teto em scripts/check-formatadores.teto.json)
node scripts/check-erro-listas.mjs   # TD-ERRO-LISTAS: tela com useQuery sem tratar o erro cai no «Nenhum…» (sem teto desde o TD-ERRO-LISTAS-e)
node scripts/check-catch-mudo.mjs   # ROB-59: .catch(() => undefined|null|{}) sem «// melhor-esforço: motivo» (teto em scripts/check-catch-mudo.teto.json)
node scripts/check-acao-sem-aviso.mjs   # QUAL-43 (ROB-86): manipulador `async` (`const x = async (…) => {` / `onClick={async …}`) com `await api.`/`.mutateAsync(` sem try/.catch deixa a falha sem aviso; embrulhe com `useAvisarFalha` (ui/useAvisarFalha.ts), `useBaixarArquivo` ou try/catch com toast(msgErro(…)); `// acao-sem-aviso:ok <motivo>` libera um ponto (teto em scripts/check-acao-sem-aviso.teto.json, zero)
node scripts/check-th-vazio.mjs   # A11Y-16/17: <th /> sem nome (use ThAcoes/ThVazio; sem teto)
node scripts/check-th-ordenavel.mjs   # A11Y-20: <th onClick> só o mouse alcança (use ThOrdenavel de ui/ui.tsx: botão dentro do th + aria-sort; sem teto)
node scripts/check-field-erro.mjs   # A11Y-19: <input>/<textarea> cru abrindo um <Field error> (use Input/Textarea de ui/ui.tsx; sem teto)
node scripts/check-field-composto.mjs   # UX-75: botão ou componente composto dentro do <Field> (<label>) pede como="div|grupo"; com `como`, todo controle precisa de aria-label (sem teto)
node scripts/check-tabela-nome.mjs   # A11Y-21: <table> sem nome acessível (use `rotulo` na TabelaResponsiva ou aria-label; teto por arquivo em scripts/check-tabela-nome.teto.json, só desce)
node scripts/check-radios-teclado.mjs   # A11Y-29: role="radiogroup" de botões sem {...radiosTeclado()} não anda pelas setas (sem teto)
# DUP-14: link do WhatsApp só em lib/whatsapp.ts (teto em scripts/check-whatsapp.teto.json).
node scripts/check-whatsapp.mjs
node scripts/check-links.mjs   # SEG-34: href de endereço vindo da API (permalink, link, url) só por linkWeb() de lib/links.ts (teto em scripts/check-links.teto.json)
node scripts/check-rotulos-auditoria.mjs   # UX-37: toda ação de auditoria do lançamento tem rótulo na tela (teto de pedido e cliente em scripts/check-rotulos-auditoria.teto.json)
node scripts/check-store-externo.mjs   # DUP-27: store externo só por lib/store-externo.ts
node scripts/check-midia.mjs   # DUP-52: matchMedia e vibrate só em lib/midia.ts (exceção: shell/modo-ui.ts)
node scripts/check-id.mjs   # ROB-48: crypto.randomUUID e Math.random().toString(36) só em lib/id.ts (novoId; exceção: painel/tipos.ts)
# DUP-26: «só os dígitos» sai de digits() em lib/format.ts; .replace(/\D/g, "") cru no web reprova.
node scripts/check-digitos.mjs   # DUP-26: sem .replace(/\D/g, "") cru; QUAL-56: sem digits( sobre documento/CNPJ (teto em scripts/check-digitos.teto.json)
node scripts/check-tipo-campo.mjs   # UX-34: sem type="number" cru no web; e-mail e telefone com kind (teto zero)
node scripts/check-atalhos.mjs   # DUP-126: seletor de «janela aberta» e teste «digitando» só em lib/atalhos.ts (exceção: lib/ir-para-erro.ts)
node scripts/check-linha-clicavel.mjs # A11Y-03: linha clicável abre pelo teclado
node scripts/check-colunas-menu.mjs   # DUP-198: menu «Colunas» só por ui/ColunasMenu.tsx (teto zero)
node scripts/check-gatilho-mais.mjs   # DUP-215: botão «Mais ações» do Popover só por ui/GatilhoMais.tsx (teto zero)
node scripts/check-corpo-lista.mjs   # DUP-219: escada carregando/erro/vazio da lista só por ui/CorpoDaLista.tsx (sem teto desde o DUP-220: qualquer escada à mão reprova; `// corpo-lista:ok <motivo>` libera um ponto)
node scripts/check-data-bang.mjs   # UX-53: sem `.data!` no `.data` de consulta (estoura a tela carregando ou com erro); leia com `?.`/`?? []` ou `const d = q.data; if (!d)`; `// data-bang:ok <motivo>` libera um ponto (teto em scripts/check-data-bang.teto.json, zero)
node scripts/check-campos-erro.mjs   # DUP-224: `Object.keys(e.fields).length` só em lib/erro.ts; use `temErrosDeCampo(e)` e `errosDeCampos(e, campo?)`; `// campos:ok <motivo>` libera um ponto (teto em scripts/check-campos-erro.teto.json, zero)
node scripts/check-chaves-consulta.mjs   # ROB-87: a 1.ª chave literal de invalidateQueries/refetchQueries/removeQueries precisa ser a 1.ª chave de alguma consulta (nome errado não invalida nada e não dá erro); chave por variável leva `// chave-dinamica: <onde a consulta monta a chave>` (teto em scripts/check-chaves-consulta.teto.json, zero)
node scripts/check-salvar-unico.mjs   # QUAL-42 (ROB-84): `<button onClick={salvar|gravar|enviar|criar|confirmar|emitir}>` sem `disabled` reenvia no duplo clique; use `useAcaoUnica` (ui/useAcaoUnica.ts) com `disabled={ocupado}`; `// salvar-unico:ok <motivo>` libera um ponto (teto em scripts/check-salvar-unico.teto.json, descendo até 0 no ROB-85)
node scripts/check-confirm-perigo.mjs   # QUAL-44 (UX-54): `confirm(título, texto, rótulo)` que começa com Excluir/Apagar/Remover/Revogar/Descartar/Inativar/Desativar/Estornar/Desfazer/Cancelar <algo> precisa do 4.º argumento `true` (botão vermelho); `// perigo:ok <motivo>` libera um ponto (sem teto: zero)
node scripts/check-dialogos.mjs   # UI-11: sem window.confirm/alert/prompt (teto zero)
node scripts/check-rolagem-lateral.mjs   # TEST-08: semRolagemLateral só em e2e/tests/helpers/layout.ts (teto zero)
node scripts/check-specs-toque.mjs   # TEST-16: spec de toque fora da regex `toque` do playwright.config.ts, ou amarrado a nome de perfil, reprova (exceção: // toque:ok motivo)
node scripts/check-specs-helpers.mjs   # TEST-27/TEST-34: cadastrarEmpresa, apiLogada, entrar, hojeBR e somaDias copiados num spec reprovam (sem teto desde o TEST-58; exceção só com // api:ok motivo), e toque de dedo (Input.dispatchTouchEvent, function centro) fora de helpers/toque.ts
node scripts/check-specs-roteiros.mjs   # TEST-60: corredor de guardas de roteiro (scripts/lib/roteiros/*.mjs): openssl/mkdtempSync num spec reprova, o certificado A1 é certificadoA1Teste (exceção: // roteiro:certificado:ok motivo); TEST-66: o anexo do extrato e o código do estabelecimento de cartões moram em helpers/cartoes.ts (regra `cartoes`); TEST-63: plano padrão, forma por tipo e conta bancária moram em helpers/financeiro-api.ts (regra `financeiro-base`)
# DUP-34: URL de Blob não nasce no render (teto em scripts/check-blob-url.teto.json).
node scripts/check-blob-url.mjs
# DUP-202: baixar arquivo da API só pelo useBaixarArquivo (teto em scripts/check-baixar-arquivo.teto.json: os 9 que não cabem no gancho).
node scripts/check-baixar-arquivo.mjs
# DUP-39: copiar para a área de transferência só por lib/copiar.ts (teto em scripts/check-copiar.teto.json).
node scripts/check-copiar.mjs
# DUP-84 (antes ROB-15): localStorage/sessionStorage só por lib/armazenamento.ts (teto zerado em scripts/check-armazenamento.teto.json).
node scripts/check-armazenamento.mjs
# DUP-51: número brasileiro («1.234,5») lido só por lib/numeros.ts (teto em scripts/check-numero-br.teto.json).
node scripts/check-numero-br.mjs
# QUAL-51: quantidade da API escrita na tela só por qtd() («2,5»), nunca `{Number(x.quantidade)}` (teto em scripts/check-quantidade-br.teto.json, `// quantidade-br:ok motivo`).
node scripts/check-quantidade-br.mjs
# DUP-161: e-mail e dia AAAA-MM-DD validados só por lib/validacao.ts (teto zero em scripts/check-validacao-duplicada.teto.json).
node scripts/check-validacao-duplicada.mjs
# UX-35: dinheiro da API («36.00») não entra cru depois de «R$ »; passa por brl/n2 (teto em scripts/check-dinheiro-cru.teto.json).
node scripts/check-dinheiro-cru.mjs
# ROB-10: ninguém monta ApiError à mão (só o api-client e o console; teto em scripts/check-apierror.teto.json).
# DUP-83: status do erro da API só por ehStatus/ehNaoEncontrado/statusDe de apps/web/src/lib/erro.ts (teto zero).
node scripts/check-apierror.mjs
# ROB-91: nada de `await api.client.`/`await clientePublico.` direto: api.call*, api.callResposta (cabeçalho) ou chamarPublico guardam o 2xx com HTML (teto zero em scripts/check-client-direto.teto.json).
node scripts/check-client-direto.mjs
# ROB-13: corpo de resposta externa com teto e pausa de produção com contexto (teto em scripts/check-go-externo.teto.json).
node scripts/check-go-externo.mjs
# TEST-86: teste Go espera a condição (dbtest.Esperar), não dorme tempo fixo (time.Sleep só com teto em scripts/check-go-testes.teto.json ou `// espera:ok motivo`).
node scripts/check-go-testes.mjs
# REG-01: registro novo sem contexto reprova (teto por arquivo, que só desce).
node scripts/check-registro.mjs
# COV-01: mapa de cobertura das rotas do router (só aviso; nunca reprova a CI).
node scripts/cobertura-rotas.mjs || echo "(mapa de cobertura de rotas indisponível; não reprova)"
# Console do dono (CD-00): outro app, outro bundle; só confere tipos e build (o JS do ERP acima não muda).
(cd apps/console && npx tsc --noEmit && npx vite build >/dev/null)
node scripts/check-esperas.mjs   # QUAL-03: sem waitForTimeout novo no E2E (teto em scripts/check-esperas.teto.json)
node scripts/check-e2e-data.mjs   # QUAL-58: spec não passa a depender do dia de hoje (teto por arquivo, que só desce, em scripts/check-e2e-data.teto.json; `// data-real: <motivo>` ou page.clock.setFixedTime)
node scripts/check-debounce.mjs   # DUP-30: atraso de digitação só por useDebouncedValor (lib/debounce.ts)
node scripts/check-periodo-fuso.mjs   # ROB-152: o período inicial das listas só por periodoDoMes() (lib/datas.ts, dia de Brasília); `mesDe(new Date())` reprova
node scripts/check-reinicio-manual.mjs   # QUAL-49: reinício «ao trocar de chave» só por useReiniciarAoTrocar (lib/useReiniciarAoTrocar.ts); `// reinicio:ok <motivo>` libera um ponto (teto em scripts/check-reinicio-manual.teto.json)
node scripts/check-listas-apoio.mjs   # DUP-115: lista de apoio com gancho (hoje /funcionarios) não vira useQuery copiado nas telas; DUP-264: busca de cliente, transportadora e fornecedor só por lib/listas-apoio.ts
node scripts/check-saida-segura.mjs   # ROB-56: formulário de rota usa useSaidaSegura (lib/saida-segura.tsx) e renderiza o aviso
# Código morto (QUAL-02): knip no web e deadcode no Go, em modo AVISO (não reprova); imprime o total, que só pode cair (scripts/codigo-morto.teto).
bash scripts/codigo-morto.sh || true
fi

if [ -n "${CI_LOCAL_SO_WEB:-}" ]; then etapa "CI local (só a etapa 3/4 web, CI_LOCAL_SO_WEB) VERDE em $COMMIT"; exit 0; fi

etapa "API-01: OpenAPI sem quebra de compatibilidade (contra o snapshot da main)"
if [ -n "${CI_LOCAL_PULAR_OPENAPI:-}" ]; then echo "pulada (CI_LOCAL_PULAR_OPENAPI)"
elif [ -n "$GO_IGUAL" ]; then echo "$GO_IGUAL"
elif BASE_OPENAPI=$(mktemp) && git show origin/main:packages/api-client/openapi.json >"$BASE_OPENAPI" 2>/dev/null; then
  # Quebra proposital: OPENAPI_ACEITAR_QUEBRA=1 e a linha "Quebra de API aceita: <motivo>" na mensagem do commit.
  if [ "${OPENAPI_ACEITAR_QUEBRA:-}" = 1 ] && ! git log origin/main..HEAD --format=%B | grep '^Quebra de API aceita: .' >/dev/null; then
    echo "OPENAPI_ACEITAR_QUEBRA=1 exige a linha 'Quebra de API aceita: <motivo>' na mensagem de algum commit do branch (origin/main..HEAD)"; rm -f "$BASE_OPENAPI"; exit 1
  fi
  (cd api && go run ./cmd/nitrous openapi-check "$BASE_OPENAPI") || { rm -f "$BASE_OPENAPI"; exit 1; }
  rm -f "$BASE_OPENAPI"
else echo "pulada: origin/main sem packages/api-client/openapi.json"; rm -f "$BASE_OPENAPI"
fi

etapa "segurança: Trivy (dependências, Dockerfiles) e Gitleaks (segredos)"
if [ -n "${CI_LOCAL_PULAR_SEGURANCA:-}" ]; then echo "pulada (CI_LOCAL_PULAR_SEGURANCA)"
else bash scripts/seguranca.sh tudo; fi

etapa "4/4 E2E inteiro (API :$API_PORTA, web :$WEB_PORTA)"
$PSQL -c "DROP DATABASE IF EXISTS $DB_E2E WITH (FORCE)" -c "CREATE DATABASE $DB_E2E"
if [ -n "${CI_LOCAL_API_IMAGEM_PRONTA:-}" ]; then docker image inspect "$IMAGEM" >/dev/null || { echo "ci-local: CI_LOCAL_API_IMAGEM_PRONTA exige a imagem $IMAGEM já carregada" >&2; exit 1; }
else docker build -q -t "$IMAGEM" api >/dev/null; fi
if [ -z "${CI_LOCAL_PULAR_SEGURANCA:-}" ]; then etapa "segurança: Trivy na imagem da API"; bash scripts/seguranca.sh imagem "$IMAGEM"; fi
# Duas CIs que sobem a API no mesmo instante disputam a migration 0038 (ALTER ROLE nitrous_sys vale para o servidor
# inteiro: "tuple concurrently updated"). Uma de cada vez até a API responder; sem flock (Git Bash), segue como antes.
TRAVA_API=""
if command -v flock >/dev/null; then exec 9>"$TEMP/ci-local-api.lock"; flock 9; TRAVA_API=1; fi
# Portas livres antes de subir a pilha: as dos serviços falsos são a da API + 2000…2400, então duas pilhas com a API a
# 100 de distância (18191 e 18391) colidem. Melhor parar aqui, com o motivo, do que no meio do docker run.
for porta in "$API_PORTA" "$WEB_PORTA" "$PWA_PORTA" "$CONSOLE_PORTA" "$ML_PORTA" "$SHOPEE_PORTA" "$NUVEMSHOP_PORTA" "$SHOPIFY_PORTA" "$TRAY_PORTA"; do
  if ss -ltnH "sport = :$porta" 2>/dev/null | grep -q .; then
    echo "ci-local: a porta $porta já está em uso (outra pilha?). Use CI_LOCAL_API_PORTA a 500 ou mais de distância das outras pilhas (ex.: 30000, 30500, 31000…)." >&2
    exit 1
  fi
done
docker run -d --name "$CONT_ML" --network "$REDE" -p "127.0.0.1:$ML_PORTA:9000" --entrypoint /mlfake "$IMAGEM" >/dev/null
docker run -d --name "$CONT_SHOPEE" --network "$REDE" -p "127.0.0.1:$SHOPEE_PORTA:9000" --entrypoint /shopeefake "$IMAGEM" >/dev/null
docker run -d --name "$CONT_NUVEMSHOP" --network "$REDE" -p "127.0.0.1:$NUVEMSHOP_PORTA:9000" --entrypoint /nuvemshopfake "$IMAGEM" -retorno "http://127.0.0.1:$API_PORTA/v1/canais/retorno/nuvemshop" >/dev/null
docker run -d --name "$CONT_SHOPIFY" --network "$REDE" -p "127.0.0.1:$SHOPIFY_PORTA:9000" --entrypoint /shopifyfake "$IMAGEM" -retorno "http://127.0.0.1:$API_PORTA/v1/canais/retorno/shopify" >/dev/null
docker run -d --name "$CONT_TRAY" --network "$REDE" -p "127.0.0.1:$TRAY_PORTA:9000" --entrypoint /trayfake "$IMAGEM" -retorno "http://127.0.0.1:$API_PORTA/v1/canais/retorno/tray" >/dev/null
docker run -d --name "$CONT_MAGALU" --network "$REDE" -p "127.0.0.1:$MAGALU_PORTA:9000" --entrypoint /magalufake "$IMAGEM" >/dev/null
docker run -d --name "$CONT_AMAZON" --network "$REDE" -p "127.0.0.1:$AMAZON_PORTA:9000" --entrypoint /amazonfake "$IMAGEM" >/dev/null
docker run -d --name "$CONT" --network "$REDE" -p "127.0.0.1:$API_PORTA:8080" \
  -e NITROUS_NUVEMSHOP_APP_ID=9001 -e NITROUS_NUVEMSHOP_CLIENT_SECRET=segredo-do-aplicativo-nuvemshop-falso -e NITROUS_NUVEMSHOP_AVISOS_URL=https://api.nitrous.test/v1/canais/avisos/nuvemshop \
  -e NITROUS_NUVEMSHOP_API_URL="http://$CONT_NUVEMSHOP:9000/2025-03" -e NITROUS_NUVEMSHOP_TOKEN_URL="http://$CONT_NUVEMSHOP:9000/apps/authorize/token" -e NITROUS_NUVEMSHOP_SITE_URL="http://127.0.0.1:$NUVEMSHOP_PORTA" \
  -e NITROUS_SHOPIFY_CLIENT_ID=shopify-client-id-falso -e NITROUS_SHOPIFY_CLIENT_SECRET=segredo-do-aplicativo-shopify-falso -e NITROUS_SHOPIFY_AVISOS_URL=https://api.nitrous.test/v1/canais/avisos/shopify \
  -e NITROUS_SHOPIFY_BASE_URL="http://$CONT_SHOPIFY:9000" -e NITROUS_SHOPIFY_SITE_URL="http://127.0.0.1:$SHOPIFY_PORTA" \
  -e NITROUS_TRAY_CONSUMER_KEY=tray-consumer-key-falsa -e NITROUS_TRAY_CONSUMER_SECRET=segredo-do-aplicativo-tray-falso -e NITROUS_TRAY_AVISOS_SEGREDO=segredo-base-dos-avisos-da-tray-falsa-0123456789 \
  -e NITROUS_TRAY_BASE_URL="http://$CONT_TRAY:9000" -e NITROUS_TRAY_SITE_URL="http://127.0.0.1:$TRAY_PORTA" \
  -e NITROUS_SHOPEE_PARTNER_ID=1000123 -e NITROUS_SHOPEE_PARTNER_KEY=chave-do-parceiro-shopee-falsa -e NITROUS_SHOPEE_PUSH_KEY=chave-do-push-shopee-falsa \
  -e NITROUS_SHOPEE_PUSH_URL=https://api.nitrous.test/v1/canais/avisos/shopee -e NITROUS_SHOPEE_API_URL="http://$CONT_SHOPEE:9000" -e NITROUS_SHOPEE_AUTH_URL="http://127.0.0.1:$SHOPEE_PORTA" \
  -e NITROUS_MAGALU_CLIENT_ID=magalu-client-falso -e NITROUS_MAGALU_CLIENT_SECRET=segredo-do-app-magalu-falso -e NITROUS_MAGALU_WEBHOOK_SECRET=segredo-do-webhook-magalu-falso \
  -e NITROUS_MAGALU_API_URL="http://$CONT_MAGALU:9000" -e NITROUS_MAGALU_TOKEN_URL="http://$CONT_MAGALU:9000" -e NITROUS_MAGALU_AUTH_URL="http://127.0.0.1:$MAGALU_PORTA" \
  -e NITROUS_AMAZON_APP_ID=amzn1.sp.solution.falso -e NITROUS_AMAZON_CLIENT_ID=amzn1.application-oa2-client.falso -e NITROUS_AMAZON_CLIENT_SECRET=segredo-do-app-amazon-falso \
  -e NITROUS_AMAZON_API_URL="http://$CONT_AMAZON:9000" -e NITROUS_AMAZON_TOKEN_URL="http://$CONT_AMAZON:9000" -e NITROUS_AMAZON_AUTH_URL="http://127.0.0.1:$AMAZON_PORTA" \
  -e NITROUS_ML_CLIENT_ID=1234567890123456 -e NITROUS_ML_CLIENT_SECRET=segredo-do-app-ml-falso -e NITROUS_ML_API_URL="http://$CONT_ML:9000" -e NITROUS_ML_AUTH_URL="http://127.0.0.1:$ML_PORTA" \
  -e NITROUS_ENV=dev -e NITROUS_LIMITE_IP_POR_MIN=100000 -e NITROUS_LIMITE_CADASTRO_IP_HORA=100000 -e NITROUS_LIMITE_CADASTRO_EMAIL=100000 -e NITROUS_LIMITE_CADASTRO_CNPJ=100000 -e NITROUS_AI_MONITOR_FALSO=1 \
  -e NITROUS_DATABASE_URL="postgres://nitrous_app:nitrous_app@postgres:5432/$DB_E2E?sslmode=disable" \
  -e NITROUS_DATABASE_ADMIN_URL="postgres://nitrous:nitrous@postgres:5432/$DB_E2E?sslmode=disable" \
  -e NITROUS_DATABASE_SYS_URL="postgres://nitrous_sys:nitrous_sys@postgres:5432/$DB_E2E?sslmode=disable" \
  -e NITROUS_JWT_SECRET=dev-secret-troque-em-producao-0123456789 \
  -e NITROUS_CONSULTAS_FAKE=true -e NITROUS_AI_FAKE=true -e NITROUS_STT_PROVEDOR=simulado -e NITROUS_MAPAS_FAKE=true -e NITROUS_PUSH_FALSO=true -e NITROUS_NFSE_SIMULADO=1 -e NITROUS_FISCAL_EMISSOR=simulado \
  -e NITROUS_BANCOS_API_SIMULADO=1 -e NITROUS_BANCO_INTER_URL=http://127.0.0.1:1 -e NITROUS_BANCO_ITAU_URL=http://127.0.0.1:1 -e NITROUS_BANCO_C6_URL=http://127.0.0.1:1 \
  -e NITROUS_STONE_FALSO=1 -e NITROUS_STONE_API_URL=http://127.0.0.1:8080/v1/teste/stone \
  -e NITROUS_TELEGRAM_FALSO=1 -e NITROUS_TELEGRAM_API_URL=http://127.0.0.1:8080/v1/teste/telegram \
  -e NITROUS_MP_FALSO=1 -e NITROUS_MP_API_URL=http://127.0.0.1:8080/v1/teste/mp -e NITROUS_MP_AUTH_URL="http://127.0.0.1:$API_PORTA/v1/teste/mp" -e NITROUS_MP_FALSO_ENTREGA=http://127.0.0.1:8080 \
  -e NITROUS_ME_FALSO=1 -e NITROUS_ME_API_URL=http://127.0.0.1:8080/v1/teste/me -e NITROUS_ME_AUTH_URL="http://127.0.0.1:$API_PORTA/v1/teste/me" \
  -e NITROUS_EMAIL_OAUTH_FALSO=1 -e NITROUS_EMAIL_OAUTH_URL=http://127.0.0.1:8080/v1/teste/email-oauth -e NITROUS_EMAIL_OAUTH_AUTH_URL="http://127.0.0.1:$API_PORTA/v1/teste/email-oauth" \
  -e NITROUS_CORREIOS_FALSO=1 -e NITROUS_CORREIOS_API_URL=http://127.0.0.1:8080/v1/teste/correios \
  -e NITROUS_JADLOG_FALSO=1 -e NITROUS_JADLOG_API_URL=http://127.0.0.1:8080/v1/teste/jadlog \
  -e NITROUS_WHATSAPP_GRAPH_FALSO=1 -e NITROUS_WHATSAPP_GRAPH_URL=http://127.0.0.1:8080/v1/teste/whatsapp-graph -e NITROUS_MENSAGERIA_SITUACAO=1 \
  -e NITROUS_APP_URL="http://127.0.0.1:$([ -n "${CI_LOCAL_E2E_DEV:-}" ] && echo "$WEB_PORTA" || echo "$PWA_PORTA")" -e NITROUS_PUBLIC_API_URL="http://127.0.0.1:$API_PORTA" \
  -e NITROUS_SMTP_ADDR=mailpit:1025 -e NITROUS_DFE_INTERVALO_MIN=0 \
  -e NITROUS_GESTAOCLICK_URL=http://127.0.0.1:9 \
  -e NITROUS_ENTRADA_XML_SEGREDO=segredo-e2e-entrada-xml-com-mais-de-32-caracteres \
  -e NITROUS_CORREIO_SEGREDO=segredo-e2e-do-correio-com-mais-de-32-caracteres -e NITROUS_CORREIO_DOMINIO=nitrous.test -e NITROUS_CORREIO_ENVIO=1 -e NITROUS_WHATSAPP_PROVEDOR=simulado -e NITROUS_WHATSAPP_WEBHOOK_SEGREDO=segredo-do-webhook-e2e-com-mais-de-32-caracteres -e NITROUS_WHATSAPP_CARENCIA_TROCA_HORAS=0 -e NITROUS_WHATSAPP_QUEDA_JANELA_MIN=0 -e NITROUS_WHATSAPP_LIMITE_IP_HORA=100000 -e NITROUS_WHATSAPP_LIMITE_EMPRESA_DIA=100000 -e NITROUS_WHATSAPP_LIMITE_GLOBAL_DIA=100000 \
  -e NITROUS_MARKETING_MAILPIT=1 -e NITROUS_SMTP_BREVO_WEBHOOK_SECRET=mk-ci-webhook \
  -e NITROUS_CONSOLE_EQUIPE=1 \
  -e NITROUS_ADMIN_PRODUTO_EMAILS=dono.desktop@nitrous.test,dono.celular@nitrous.test,dono.celular-pequeno@nitrous.test,dono.tablet-retrato@nitrous.test,dono.tablet-paisagem@nitrous.test,dono.tablet-1024@nitrous.test,admin-plataforma.desktop@nitrous.test,admin-plataforma.celular@nitrous.test,admin-plataforma.celular-pequeno@nitrous.test,admin-plataforma.tablet-retrato@nitrous.test,admin-plataforma.tablet-paisagem@nitrous.test,admin-plataforma.tablet-1024@nitrous.test \
  "$IMAGEM" >/dev/null
for i in $(seq 1 60); do curl -sf "http://127.0.0.1:$API_PORTA/readyz" >/dev/null && break; sleep 2; done
curl -sf "http://127.0.0.1:$API_PORTA/readyz" >/dev/null || { docker logs --tail 40 "$CONT"; exit 1; }
[ -n "$TRAVA_API" ] && flock -u 9
(cd apps/web && NITROUS_API_URL="http://127.0.0.1:$API_PORTA" exec node node_modules/vite/bin/vite.js --host 127.0.0.1 --port "$WEB_PORTA" --strictPort >"$TEMP/ci-local-vite-$NOME.log" 2>&1) &
VITE_PID=$!
(cd apps/web && NITROUS_API_URL="http://127.0.0.1:$API_PORTA" exec node node_modules/vite/bin/vite.js preview --host 127.0.0.1 --port "$PWA_PORTA" --strictPort >"$TEMP/ci-local-preview-$NOME.log" 2>&1) &
PREVIEW_PID=$!
(cd apps/console && NITROUS_API_URL="http://127.0.0.1:$API_PORTA" exec node node_modules/vite/bin/vite.js preview --host 127.0.0.1 --port "$CONSOLE_PORTA" --strictPort >"$TEMP/ci-local-console-$NOME.log" 2>&1) &
CONSOLE_PID=$!
for i in $(seq 1 60); do curl -sf "http://127.0.0.1:$WEB_PORTA/" >/dev/null && break; sleep 1; done
E2E_WEB="http://127.0.0.1:$PWA_PORTA"; [ -n "${CI_LOCAL_E2E_DEV:-}" ] && E2E_WEB="http://127.0.0.1:$WEB_PORTA"
for i in $(seq 1 30); do curl -sf "http://127.0.0.1:$PWA_PORTA/" >/dev/null && break; sleep 1; done
for i in $(seq 1 30); do curl -sf "http://127.0.0.1:$CONSOLE_PORTA/" >/dev/null && break; sleep 1; done
# TEST-26: uma só lista de variáveis da pilha E2E, usada pelo E2E principal e pela estabilidade (scripts/testes/ci-local-pilha.test.mjs confere).
# sqlNoBanco usa o banco efêmero da API. Sem E2E_DB, parte dos specs simula a resposta ou termina antes da verificação do servidor.
PILHA_E2E=(E2E_DB="$DB_E2E" E2E_DB_LIMITES="$DB_E2E" E2E_MARKETING_WEBHOOK=mk-ci-webhook E2E_CONSOLE_URL="http://127.0.0.1:$CONSOLE_PORTA" E2E_PWA_URL="http://127.0.0.1:$PWA_PORTA" E2E_DEV_URL="http://127.0.0.1:$WEB_PORTA" E2E_WEB_URL="$E2E_WEB" E2E_API_URL="http://127.0.0.1:$API_PORTA" E2E_ML_URL="http://127.0.0.1:$ML_PORTA" E2E_SHOPEE_URL="http://127.0.0.1:$SHOPEE_PORTA" E2E_NUVEMSHOP_URL="http://127.0.0.1:$NUVEMSHOP_PORTA" E2E_SHOPIFY_URL="http://127.0.0.1:$SHOPIFY_PORTA" E2E_TRAY_URL="http://127.0.0.1:$TRAY_PORTA" E2E_MAGALU_URL="http://127.0.0.1:$MAGALU_PORTA" E2E_AMAZON_URL="http://127.0.0.1:$AMAZON_PORTA")
rm -f e2e/test-results/relatorio.json   # TEST-25: relatório novo a cada rodada (o reporter json do playwright.config.ts o escreve)
# Por perfil, com resultado salvo e retomada (CI_LOCAL_RETOMAR=1; veja o cabeçalho de scripts/e2e-fatias.sh): junta os relatórios em e2e/test-results/relatorio.json.
env "${PILHA_E2E[@]}" bash scripts/e2e-fatias.sh rodar "$NOME"
node scripts/check-e2e-puladas.mjs   # TEST-25: teste pulado por falta de variável da pilha (E2E_ML_URL etc.) reprova; teto em scripts/check-e2e-puladas.teto.json

# TEST-05 (desligado por padrão): CI_LOCAL_ESTABILIDADE=1 roda, em modo aviso (nunca reprova), os testes novos ou alterados repetidos
# e embaralhados (scripts/estabilidade.sh) com a pilha desta CI. Não muda nada quando a variável não está definida.
if [ -n "${CI_LOCAL_ESTABILIDADE:-}" ]; then
  etapa "estabilidade: testes novos ou alterados (aviso)"
  ESTABILIDADE_AVISO=1 NITROUS_TEST_DB="$DB_GO" ESTAB_VAGA="" env "${PILHA_E2E[@]}" bash scripts/estabilidade.sh || true   # TEST-26: mesma pilha do E2E principal
fi

bash scripts/e2e-fatias.sh limpar "$NOME"   # tudo verde: apaga o estado guardado para a retomada
etapa "CI local VERDE em $COMMIT"
