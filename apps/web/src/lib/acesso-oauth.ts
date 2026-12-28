/** O que um conjunto de escopos do OAuth (MCP) deixa o aplicativo fazer, em palavras: a tela «Permitir» e «Aplicativos conectados». */
export function acessoOAuth(escopos: readonly string[]) {
  const le = escopos.includes("mcp:read");
  const grava = escopos.includes("mcp:write");
  if (le && grava) return { rotulo: "Consultar e alterar", verbo: "ler e alterar" };
  return grava ? { rotulo: "Apenas alterar", verbo: "alterar" } : { rotulo: "Só consultar", verbo: "ler" };
}
