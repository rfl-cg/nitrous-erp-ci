/**
 * DUP-84: armazenamento do navegador (`localStorage` e `sessionStorage`) num lugar só. Nenhuma função lança: armazenamento
 * bloqueado (aba privada, política da empresa), cheio, ausente (ReferenceError), JSON corrompido ou valor de outro formato
 * caem no padrão, e a tela segue. Quem precisa saber se gravou usa o `boolean` de `gravar`/`gravarJson`/`apagar`.
 * Generaliza o padrão de `lib/prefs-local.ts` (ROB-15), que passa a usar este módulo. O formato gravado é o de sempre:
 * texto puro em `gravar`, `JSON.stringify` do valor em `gravarJson`.
 * A guarda `scripts/check-armazenamento.mjs` reprova `localStorage.`/`sessionStorage.` fora deste arquivo.
 */
export type Area = "local" | "sessao";

/** CD-17: a chave (em `sessionStorage`) que marca a aba de acesso de suporte; ver `lib/suporte.ts`. */
export const MARCA_SUPORTE = "nitrous.suporte";
type Loja = Pick<Storage, "getItem" | "setItem" | "removeItem">;

// CD-17 (SUP-01): na aba de suporte nada fica neste aparelho. O `localStorage` é o mesmo das abas de quem atende: gravar e apagar valem
// só na memória desta aba (somem com ela); ler continua vendo o que o aparelho já tinha (tema, tamanho da tela).
const sombra = new Map<string, string | null>();
const soNaMemoria: Loja = {
  getItem: (chave) => (sombra.has(chave) ? sombra.get(chave)! : localStorage.getItem(chave)),
  setItem: (chave, texto) => void sombra.set(chave, texto),
  removeItem: (chave) => void sombra.set(chave, null),
};
export function abaDeSuporte(): boolean {
  try {
    return sessionStorage.getItem(MARCA_SUPORTE) !== null;
  } catch {
    // melhor-esforço: sem sessionStorage não há aba de suporte (o token dela mora lá)
    return false;
  }
}

// Acessar `localStorage` pode lançar (SecurityError com cookies bloqueados; ReferenceError fora do navegador): só dentro de try.
const loja = (area: Area): Loja => (area === "sessao" ? sessionStorage : abaDeSuporte() ? soNaMemoria : localStorage);

/** A área `local` para quem precisa do objeto (preferências de tela). Pode lançar: use dentro de try. */
export const areaLocal = (): Loja => loja("local");

/** Apaga tudo o que esta aba guardou no `sessionStorage` (fim do acesso de suporte). */
export function esvaziarSessao(): void {
  try {
    sessionStorage.clear();
  } catch {
    // melhor-esforço: sem sessionStorage não há o que apagar
  }
}

/** O texto guardado, ou null se não há ou se o armazenamento falha. */
export function ler(area: Area, chave: string): string | null {
  try {
    return loja(area).getItem(chave);
  } catch {
    // melhor-esforço: sem armazenamento (cookies bloqueados, modo privado): lê como se não houvesse o valor
    return null;
  }
}

/** Grava o texto como está. Devolve false se o armazenamento falhou (o valor vale só nesta tela). */
export function gravar(area: Area, chave: string, texto: string): boolean {
  try {
    loja(area).setItem(chave, texto);
    return true;
  } catch {
    // melhor-esforço: sem armazenamento (cookies bloqueados, modo privado): quem chama usa o false e o valor vale só nesta tela
    return false;
  }
}

/** Apaga toda chave que começa com `prefixo` (dados por pessoa que não podem ficar para a próxima). */
export function apagarPorPrefixo(area: Area, prefixo: string): void {
  try {
    const todas = area === "sessao" ? sessionStorage : localStorage;
    // de trás para a frente: apagar encurta a lista
    for (let i = todas.length - 1; i >= 0; i--) {
      const chave = todas.key(i);
      if (chave?.startsWith(prefixo)) apagar(area, chave);
    }
  } catch {
    // melhor-esforço: sem armazenamento (cookies bloqueados, modo privado) não há o que apagar
  }
}

/** Apaga a chave. Devolve false se o armazenamento falhou. */
export function apagar(area: Area, chave: string): boolean {
  try {
    loja(area).removeItem(chave);
    return true;
  } catch {
    // melhor-esforço: sem armazenamento (cookies bloqueados, modo privado): quem chama usa o false e o valor vale só nesta tela
    return false;
  }
}

/** Lê e apaga (uso único). Sem valor guardado, nada é apagado e volta null. */
export function consumir(area: Area, chave: string): string | null {
  const bruto = ler(area, chave);
  if (bruto !== null) apagar(area, chave);
  return bruto;
}

/** Diz se dá para gravar nesta área agora (grava e apaga uma chave de teste). */
export function disponivel(area: Area): boolean {
  const k = "nitrous:teste-armazenamento";
  return gravar(area, k, "1") && apagar(area, k);
}

/** Interpreta o texto guardado: ausente, JSON inválido, `null` ou valor recusado por `valida` dão o padrão. */
function interpretar<T>(bruto: string | null, padrao: T, valida?: (v: unknown) => v is T): T {
  if (bruto === null) return padrao;
  try {
    const v: unknown = JSON.parse(bruto);
    if (v === null || v === undefined) return padrao;
    if (valida && !valida(v)) return padrao;
    return v as T;
  } catch {
    return padrao;
  }
}

/** Lê um valor gravado com `gravarJson`. Sem `valida`, vale o que veio (o chamador confia no formato). */
export function lerJson<T>(area: Area, chave: string, padrao: T, valida?: (v: unknown) => v is T): T {
  return interpretar(ler(area, chave), padrao, valida);
}

/** Grava `JSON.stringify(valor)`. Devolve false se o armazenamento falhou. */
export function gravarJson(area: Area, chave: string, valor: unknown): boolean {
  return gravar(area, chave, JSON.stringify(valor));
}

/** Lê, apaga (uso único) e valida. Sem valor guardado, nada é apagado e volta o padrão. */
export function consumirJson<T>(area: Area, chave: string, padrao: T, valida?: (v: unknown) => v is T): T {
  return interpretar(consumir(area, chave), padrao, valida);
}
