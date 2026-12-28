#!/bin/bash
# Checagem prévia de um porte/tarefa (~5–10 min): pega cedo o que hoje só aparecia depois de 1 h de fila.
# Uso: bash scripts/porte-preflight.sh <nome>   (raiz do worktree). Parte 1 sem banco; parte 2 com banco próprio, pela fila.
set -u
n=${1:?nome}; falhou=0
export NITROUS_TEST_DATABASE_URL=postgres://x@127.0.0.1:1/x NITROUS_TEST_DATABASE_ADMIN_URL=postgres://x@127.0.0.1:1/x  # a parte 1 nunca toca o banco compartilhado
echo "== 1/2 sem banco"
python3 - <<'PY' || falhou=1
import glob,re,sys
ruim=[]
for p in sorted(glob.glob('api/migrations/*.sql')):
    dentro=False
    for i,l in enumerate(open(p,encoding='utf-8'),1):
        if 'StatementBegin' in l: dentro=True
        if 'StatementEnd' in l: dentro=False
        if re.search(r'\bDO\s+\$\$|\bAS\s+\$\$|\$\$\s*LANGUAGE|\$function\$',l) and not dentro: ruim.append(f'{p}:{i}')
if ruim: print('bloco $$ fora de -- +goose StatementBegin/End (o goose parte o bloco):\n  '+'\n  '.join(ruim)); sys.exit(1)
nums={}
for p in glob.glob('api/migrations/*.sql'):
    m=re.match(r'api/migrations/(\d+)_',p); nums.setdefault(m.group(1),[]).append(p)
dup=[v for v in nums.values() if len(v)>1]
if dup: print('número de migration repetido:',dup); sys.exit(1)
print('migrations ok')
PY
(cd api && [ -z "$(gofmt -l .)" ] && nice -n 15 go vet ./... ) || { echo "gofmt/vet falhou"; falhou=1; }
saida=$(cd api && nice -n 15 go test -count=1 ./internal/platform/arqtest/ ./internal/arquitetura/ ./internal/mcpparidade/ 2>&1) || falhou=1
echo "$saida" | grep -E '^(FAIL|--- FAIL|ok)|\.go:[0-9]+:' | head -30
[ $falhou = 0 ] || { echo "PREFLIGHT VERMELHO (parte sem banco): corrija antes de enfileirar"; exit 1; }
echo "== 2/2 com banco (guardas rápidas: migrations sobem, índices de FK, permissões, paridade, isolamento)"
bash scripts/teste-banco-fila.sh "pre$n" '^(TestArquitetura.*|TestPermVarreduraRotasSemPermissao|TestIsolamento.*|Test.*Paridade.*)$'
echo "Acompanhe: tail -f ~/nitrous-cache/logs/go-pre$n.log  (sai com «== FIM rc=0» quando verde)"
