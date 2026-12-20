// Sem imports de propósito (núcleo puro, testável no node).
/**
 * SEG-34: o endereço de um anúncio vem de terceiro (o canal, ou a URL que o lojista escreveu na loja) e a tela o põe num `href`.
 * React escapa o texto mas não barra `javascript:` nem `data:`. Devolve o próprio texto só quando é um endereço absoluto `http:`
 * ou `https:` com servidor e sem «usuário:senha@»; senão `undefined` (a tela esconde o botão). Espelha `canais.permalinkSeguro` (Go).
 */
export function linkWeb(url: string | null | undefined): string | undefined {
  if (!url) return undefined;
  let u: URL;
  try {
    u = new URL(url); // sem base: «//a.com» e «/x» não são endereços absolutos e caem aqui
  } catch { // melhor-esforço: texto que não é URL vira «sem link» (a tela esconde o botão)
    return undefined;
  }
  if (u.protocol !== "http:" && u.protocol !== "https:") return undefined;
  if (!u.hostname || u.username || u.password) return undefined;
  return url;
}
