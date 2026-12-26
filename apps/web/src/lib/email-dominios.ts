// Regras de domínio do campo de e-mail (`ui/EmailInput`): o que sugerir depois do `@` e qual erro de digitação apontar.
// Puro e sem dependência: o ERP e o console usam o mesmo, e o teste de node o importa direto. Nada aqui consulta o
// servidor nem diz se o e-mail existe.

/** Os domínios mais usados no Brasil, na ordem em que aparecem. */
export const DOMINIOS = ["gmail.com", "hotmail.com", "outlook.com", "yahoo.com.br", "icloud.com", "live.com", "uol.com.br", "bol.com.br", "terra.com.br"];

/** Domínios que existem e se parecem com os de cima: digitados por inteiro, não geram lista nem correção. */
const LEGITIMOS = new Set([
  "mail.com", "email.com", "ymail.com", "gmx.com", "yahoo.com", "yahoo.com.ar", "hotmail.com.br", "outlook.com.br", "live.com.br",
  "hotmail.es", "outlook.es", "outlook.pt", "hotmail.fr", "hotmail.it", "hotmail.co.uk", "live.com.pt", "msn.com", "aol.com",
  "me.com", "mac.com", "proton.me", "protonmail.com", "zoho.com", "ig.com.br", "globo.com", "globomail.com", "r7.com",
]);

/** Onde vale corrigir uma letra errada, a mais, a menos ou trocada: nomes longos, em que o engano é o provável. */
const PROVEDORES = ["gmail.com", "hotmail.com", "outlook.com", "yahoo.com.br", "icloud.com"];
/** Enganos que ficam a mais de uma letra do certo. */
const ENGANOS: Record<string, string> = { "gmail.com.br": "gmail.com", gmail: "gmail.com", hotmail: "hotmail.com", outlook: "outlook.com", icloud: "icloud.com" };

const SEPARADOR = /[;,]/;
const conhecido = (d: string, empresa?: string) => DOMINIOS.includes(d) || LEGITIMOS.has(d) || d === empresa;

/** O domínio da empresa para sugerir: o do e-mail de quem está logado, quando não é de um provedor comum. */
export function dominioProprio(email: string | undefined): string | undefined {
  const d = email?.split("@")[1]?.trim().toLowerCase();
  return d && d.includes(".") && !DOMINIOS.includes(d) && !LEGITIMOS.has(d) ? d : undefined;
}

/** O último endereço de um campo com vários (separados por `;` ou `,`): o que vem antes, a parte antes do `@` e o domínio. */
export function ultimoEndereco(valor: string) {
  let inicio = 0;
  for (let i = valor.length - 1; i >= 0; i--) if (SEPARADOR.test(valor[i])) { inicio = i + 1; break; }
  const trecho = valor.slice(inicio);
  const arroba = trecho.indexOf("@");
  // sem `@`, com dois, com nada antes dele ou com espaço no meio: não há o que completar
  const completavel = /\S/.test(trecho.slice(0, Math.max(arroba, 0))) && arroba === trecho.lastIndexOf("@") && !/\S\s/.test(trecho);
  return { antes: valor.slice(0, inicio + (completavel ? arroba + 1 : 0)), dominio: completavel ? trecho.slice(arroba + 1).toLowerCase() : null };
}

/** Domínios que completam o que já foi digitado depois do `@`. Domínio inteiro e conhecido não abre lista. */
export function sugestoesDeDominio(valor: string, empresa?: string): string[] {
  const { dominio } = ultimoEndereco(valor);
  if (dominio === null || conhecido(dominio, empresa)) return [];
  return [...new Set([...(empresa ? [empresa] : []), ...DOMINIOS])].filter((d) => d.startsWith(dominio));
}

/**
 * Enter e Tab só aceitam a primeira sugestão sozinhos enquanto a pessoa ainda escreve o nome do domínio. Depois de um
 * final completo («gmail.co», «empresa.com») o que foi digitado fica, a não ser que ela escolha na lista.
 */
export const aceitaSozinho = (valor: string) => !/\.[a-z]{2,}$/.test(ultimoEndereco(valor).dominio ?? "");

/** Troca o domínio do último endereço. */
export const completarDominio = (valor: string, dominio: string) => ultimoEndereco(valor).antes + dominio;

/** Uma letra a mais, a menos, errada, ou duas vizinhas trocadas. */
function umEngano(a: string, b: string) {
  if (a === b || Math.abs(a.length - b.length) > 1) return false;
  let i = 0;
  while (i < a.length && a[i] === b[i]) i++;
  const resto = (x: number, y: number) => a.slice(i + x) === b.slice(i + y);
  return resto(1, 1) || resto(1, 0) || resto(0, 1) || (a[i] === b[i + 1] && a[i + 1] === b[i] && resto(2, 2));
}

/** O domínio certo para um que parece digitado errado, ou `null`. Só sugere: quem troca é a pessoa. */
export function corrigirDominio(dominio: string, empresa?: string): string | null {
  const d = dominio.toLowerCase();
  if (!d || conhecido(d, empresa)) return null;
  // finais que não existem: «.con», «.cmo», «.com.b»
  const final = d
    .replace(/\.(con|cmo|ocm|comm|vom|xom|cpm|coom|cim)(?=$|\.br$)/, ".com")
    .replace(/\.(com\.(b|rb|bt|vr|brr)|combr)$/, ".com.br");
  const engano = ENGANOS[final] ?? (conhecido(final, empresa) ? undefined : PROVEDORES.find((p) => umEngano(final, p)));
  if (engano) return engano;
  return final === d ? null : final;
}

/** O primeiro endereço do campo com domínio provavelmente errado: o que foi digitado, o certo e o valor já corrigido. */
export function correcaoDeEmail(valor: string, empresa?: string) {
  const pedacos = valor.split(/([;,])/);
  for (let i = 0; i < pedacos.length; i += 2) {
    const m = /^(\s*[^\s@]+@)([^\s@]+)(\s*)$/.exec(pedacos[i]);
    const certo = m && corrigirDominio(m[2], empresa);
    if (!m || !certo) continue;
    const digitado = m[2].toLowerCase();
    pedacos[i] = m[1] + certo + m[3];
    // o último endereço ainda pode estar pela metade: «gmail.co» a caminho de «gmail.com»
    const escrevendo = i === pedacos.length - 1 && !m[3] && DOMINIOS.some((d) => d.startsWith(digitado));
    return { dominio: certo, valor: pedacos.join(""), escrevendo };
  }
  return null;
}
