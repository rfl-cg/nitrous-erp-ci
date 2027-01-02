// Edição de permissões de um grupo. Curingas ("*", "vendas.*") dão o que nenhuma chave do catálogo dá
// (ex.: todas as lojas), então só são desfeitos quando é preciso bloquear algo que eles cobrem.

export const cobre = (padrao: string, chave: string) => padrao === chave || padrao === "*" || (padrao.endsWith(".*") && chave.startsWith(padrao.slice(0, -1)));

export const inclui = (lista: string[], chave: string) => lista.some((p) => cobre(p, chave));

/** Decide o que a pessoa vê (menu e botões): "a|b" = qualquer uma das alternativas; sem lista, nada. */
export const podeComPermissoes = (permissoes: string[] | undefined, perm: string, negadas?: string[]) =>
  perm.split("|").some((alt) => inclui(permissoes ?? [], alt) && !negadas?.includes(alt)); // PERM-22: «negadas» são ações exatas que as camadas novas tiraram

/** Libera as chaves sem mexer no que já existe (curingas ficam como estão). */
export const liberar = (lista: string[], chaves: string[]) => [...new Set([...lista, ...chaves.filter((c) => !inclui(lista, c))])];

/**
 * Bloqueia as chaves. Só os curingas que cobrem alguma delas são trocados pelas chaves do catálogo que cobriam
 * (menos as bloqueadas); os demais curingas e chaves permanecem. `perdeTodasLojas` avisa quando o "*" foi desfeito.
 */
export function bloquear(lista: string[], chaves: string[], catalogo: string[]) {
  const sai = (c: string) => chaves.includes(c);
  const out = new Set<string>();
  for (const p of lista) {
    if (!p.includes("*")) {
      if (!sai(p)) out.add(p);
    } else if (chaves.some((c) => cobre(p, c))) {
      for (const c of catalogo) if (cobre(p, c) && !sai(c)) out.add(c);
    } else out.add(p);
  }
  return { permissoes: [...out], perdeTodasLojas: lista.includes("*") && !out.has("*") };
}

// PERM-18b: recursos sem caminho de impressão. A chave «.imprimir» deles segue no catálogo (há grupos com ela gravada), mas a tela não
// oferece uma negação que não faria nada. Ganhou impressão? Tire daqui.
const SEM_IMPRESSAO = ["cadastros.fornecedores", "cadastros.transportadoras", "itens.servicos", "estoque.cotacoes"].map((r) => `${r}.imprimir`);
export const temEfeito = (chave: string) => !SEM_IMPRESSAO.includes(chave);

/** Pseudo-permissão do menu (PERM-17): quem não vê dados de crédito não vê o que é só crédito. */
export const VER_CREDITO = "acesso:credito";
