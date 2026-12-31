#!/usr/bin/env bash
# QUAL-02: código morto, em modo AVISO (nunca reprova). Web: knip (knip.json). Go: deadcode -test (scripts/go-checks.sh morto).
# Imprime o total de cada um e avisa se passou do teto de scripts/codigo-morto.teto; o teto só pode cair: ao limpar mais,
# baixe o número no mesmo commit. Detalhes e exceções: docs/codigo-morto.md.
# Uso: bash scripts/codigo-morto.sh [-v]   (-v lista os achados)
set -uo pipefail
raiz="$(cd "$(dirname "$0")/.." && pwd)"
cd "$raiz"
teto() { sed -n "s/^$1=//p" scripts/codigo-morto.teto; }

web_json="$(npx knip --no-progress --reporter json 2>/dev/null || true)"
web_lista=""
[ "${1:-}" = "-v" ] && web_lista="$(npx knip --no-progress --reporter compact 2>/dev/null || true)"
web=$(printf '%s' "$web_json" | node -e '
  let s=""; process.stdin.on("data",d=>s+=d).on("end",()=>{
    let j; try { j=JSON.parse(s) } catch { console.log("?"); return }
    let n=(j.files||[]).length;
    for (const i of j.issues||[]) for (const [k,v] of Object.entries(i)) {
      if (k==="file") continue;
      n += Array.isArray(v) ? v.length : Object.values(v).reduce((a,x)=>a+x.length,0);
    }
    console.log(n);
  })')
# Só a saída padrão conta (mensagem do compilador não vira achado); se o deadcode falhar (sem rede, build quebrado),
# o total vira "?" e o teto não é conferido, como no web.
go_erro="$(mktemp)"; trap 'rm -f "$go_erro"' EXIT
if go_lista="$(bash scripts/go-checks.sh morto 2>"$go_erro")"; then
  go_n=$(printf '%s' "$go_lista" | grep -c 'unreachable func' || true)
else
  go_n="?"; echo "AVISO: o deadcode falhou; total do Go desconhecido:"; tail -5 "$go_erro"
fi

if [ "${1:-}" = "-v" ]; then printf '%s\n' "$web_lista" "$go_lista"; fi
echo "código morto (aviso): web (knip) = $web (teto $(teto web)); Go (deadcode) = $go_n (teto $(teto go))"
[ "$web" != "?" ] && [ "$web" -gt "$(teto web)" ] && echo "AVISO: o web passou do teto; remova o código novo sem uso ou registre a exceção (docs/codigo-morto.md)."
[ "$go_n" != "?" ] && [ "$go_n" -gt "$(teto go)" ] && echo "AVISO: o Go passou do teto; remova a função sem uso ou registre a exceção (api/deadcode-excecoes.txt)."
exit 0
