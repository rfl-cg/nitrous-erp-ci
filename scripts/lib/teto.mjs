// Miolo comum dos guardas com teto (GUARD-01 `check-css`, QUAL-03 `check-esperas`; QUAL-04).
// Um teto é um JSON `chave -> { max, motivo }` (o `check-css` agrupa por regra: `regra -> arquivo -> { max, motivo }`).
// Passou do teto, ou apareceu fora da lista (quando o guarda não aceita ocorrência nova sem motivo) = erro;
// ficou abaixo, ou sumiu = aviso para baixar o teto. O teto só desce.
import { existsSync, readFileSync } from "node:fs";

// Lê o teto; arquivo ausente = teto vazio.
export function lerTeto(caminho) {
  return existsSync(caminho) ? JSON.parse(readFileSync(caminho, "utf8")) : {};
}

// Teto de dois níveis (regra -> arquivo) vira plano: chave "regra\tarquivo". `chave` e `partes` convertem de e para o plano.
const SEP = "\t";
export const chave = (...partes) => partes.join(SEP);
export const partes = (k) => k.split(SEP);
export function achatarTeto(teto) {
  const plano = {};
  for (const [a, porB] of Object.entries(teto)) for (const [b, v] of Object.entries(porB)) plano[chave(a, b)] = v;
  return plano;
}

// uso: { chave: lista de ocorrências } (a ordem de inserção define a ordem das mensagens); teto: { chave: { max } } plano.
// Mensagens vêm do guarda, para a saída de cada um continuar a mesma:
//   acima(chave, lista, max)  passou do teto (chave presente no teto, ou ausente quando `novo` não é dado: max = 0)
//   novo(chave, lista)        opcional: chave fora do teto; sem ela vale `acima` com max 0
//   abaixo(chave, lista, max) ficou abaixo do teto
//   sumiu(chave)              chave do teto sem nenhuma ocorrência
export function compararComTeto(uso, teto, { acima, novo, abaixo, sumiu }) {
  const erros = [];
  const avisos = [];
  for (const [k, lista] of Object.entries(uso)) {
    const t = teto[k];
    if (!t && novo) { erros.push(novo(k, lista)); continue; }
    const max = t?.max ?? 0;
    if (lista.length > max) erros.push(acima(k, lista, max));
    else if (lista.length < max) avisos.push(abaixo(k, lista, max));
  }
  for (const k of Object.keys(teto)) if (!uso[k]?.length) avisos.push(sumiu(k));
  return { erros, avisos };
}

// Imprime avisos (no canal dado: "log" ou "warn") e erros; devolve true quando há erro (o guarda sai com 1).
export function imprimir({ erros, avisos }, { canalAviso = "warn", prefixoAviso = "aviso:", cabecalho, prefixoErro = "ERRO:" } = {}) {
  for (const a of avisos) console[canalAviso](prefixoAviso, a);
  if (!erros.length) return false;
  if (cabecalho) console.error(cabecalho);
  for (const e of erros) console.error(prefixoErro, e);
  return true;
}
