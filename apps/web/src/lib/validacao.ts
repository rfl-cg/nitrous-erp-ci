// Validação do VALOR de campos que várias telas conferiam cada uma do seu jeito (DUP-161). A mensagem de erro continua
// de cada tela; aqui fica só a regra do que vale. O teclado e o `inputmode` do campo são do `<Input kind="email">`.

const TAMANHO_MAX_EMAIL = 254;
// Parte local e domínio: pedaços sem espaço, controle nem os especiais de endereço `()<>[]:;@\,"`, separados por ponto único.
// É o que o `net/mail` do Go aceita como átomo; o ponto no começo, no fim ou em dobro não passa.
const PEDACO = String.raw`[^\s\p{Cc}()<>\[\]:;@\\,".]+`;
const RE_ATOMO = new RegExp(String.raw`^${PEDACO}(?:\.${PEDACO})*$`, "u");

/**
 * `s` é só um endereço de e-mail completo, como «nome@empresa.com.br»? Espelha `texto.EmailValido`
 * (api/internal/platform/texto/email.go), a validação única de e-mail do produto: sem nome na frente («Fulano <a@b.com>»),
 * sem espaço nem controle, até 254 bytes, **um** `@`, parte local não vazia e domínio com ponto que não começa nem termina
 * em ponto. Apara os espaços das pontas, como as telas já faziam antes de enviar; o resto do texto não muda.
 */
export function emailValido(s: string | null | undefined): boolean {
  const t = (s ?? "").trim();
  if (!t || new TextEncoder().encode(t).length > TAMANHO_MAX_EMAIL) return false;
  const partes = t.split("@");
  if (partes.length !== 2) return false;
  const [local, dominio] = partes;
  return RE_ATOMO.test(local) && RE_ATOMO.test(dominio) && dominio.includes(".");
}

// «Fulano <a@b.com>» e «"Silva, Fulano" <a@b.com>»: nome (entre aspas ou em palavras, sem `@`, `<>` nem vírgula solta) e o endereço entre `<>`.
// O `\s*` antes do `<` só vale depois do nome entre aspas. O nome em palavras já aceita espaço; depois dele só entra o
// branco de controle (tab etc.), que começa num ponto fixo: repetir o espaço aí deixava a expressão quadrática num texto longo sem `<`.
const RE_NOME_ENDERECO = /^(?:"(?:[^"\\\r\n]|\\.)*"\s*|[^<>"@,\s\p{Cc}][^<>"@,\p{Cc}]*(?:[\t\v\f\r][ \t\v\f\r]*)?)?<([^<>\s]+)>$/u;

// Comentários de RFC 5322 no fim, «a@b.com (Fulano)», «Fulano <a@b.com> (x)» ou «a@b.com (a) (b)»: cadastro antigo pode ter
// guardado assim. Sem expressão regular (uma com `\s*` sem âncora no começo fica quadrática em texto longo): corta do último
// «(» enquanto o texto terminar em «)» e o trecho não tiver outro parêntese.
function semComentariosFinais(s: string): string {
  let t = s.trimEnd();
  while (t.endsWith(")")) {
    const i = t.lastIndexOf("(");
    if (i < 0 || t.slice(i + 1, -1).includes(")")) break;
    t = t.slice(0, i).trimEnd();
  }
  return t;
}

/**
 * O endereço de envio de um e-mail **que já estava gravado** (cadastro antigo): o próprio texto quando já é só o endereço, ou
 * o de dentro de «Fulano <a@b.com>»; comentários simples no fim «(…)» são ignorados; qualquer outra coisa volta vazia. Espelha
 * `texto.EnderecoEmail` do Go (api/internal/platform/texto/email.go) nas formas que cadastro costuma ter. **Ficam de fora**
 * (o Go aceita, aqui voltam vazios): grupo («Grupo: <a@b.com>;»), domínio literal («<a@[1.2.3.4]>»), comentário no começo
 * ou no meio do texto, comentário aninhado («(a (b))») e parêntese escapado («(x\\)y)»). Só para valor vindo do cadastro: o que a pessoa digita continua exigindo `emailValido`.
 */
export function extrairEmail(s: string | null | undefined): string {
  const t = (s ?? "").trim();
  if (emailValido(t)) return t;
  const sem = semComentariosFinais(t);
  if (emailValido(sem)) return sem.trim();
  const m = RE_NOME_ENDERECO.exec(sem);
  return m && emailValido(m[1]) ? m[1] : "";
}

/** `s` é um dia `AAAA-MM-DD` que existe no calendário («2026-02-30» e «2026-13-01» são falsos)? Não apara nem aceita hora. */
export function dataIsoValida(s: string | null | undefined): boolean {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(s ?? "");
  if (!m) return false;
  const [a, mes, dia] = [Number(m[1]), Number(m[2]), Number(m[3])];
  // `setUTCFullYear` (e não `Date.UTC`, que lê os anos 0 a 99 como 1900 a 1999) e depois conferir se nada rolou para o mês seguinte.
  const d = new Date(0);
  d.setUTCFullYear(a, mes - 1, dia);
  return d.getUTCFullYear() === a && d.getUTCMonth() === mes - 1 && d.getUTCDate() === dia;
}
