// CEL-01: a regra da barra de baixo do celular. Cinco lugares saídos das permissões (nunca do nome do grupo):
// dono e administrador, vendedor, financeiro, estoquista, entregador e, fora desses, os dois módulos em que a pessoa mais pode.
// O botão do meio cria o que está na tela. Tudo aqui é puro (testado em apps/web/tests/celular-barra.test.mjs);
// o desenho fica em `CascaCelular.tsx`.
import { gruposVisiveis, itensDe, moduloVisivel, type Modulo } from "../modules.ts";

export type Pode = (perm: string) => boolean;
export type Pessoa = {
  can: Pode;
  /** Acesso só ao Modo vendedor: as telas do ERP não abrem. */
  soCampo?: boolean;
};

export type Perfil = "dono" | "vendedor" | "financeiro" | "estoque" | "entregador" | "outro";

export type Icone =
  | "inicio" | "hoje" | "vendas" | "financeiro" | "clientes" | "pedidos" | "a-pagar" | "a-receber"
  | "produtos" | "contagens" | "entregas" | "catalogo" | "menu" | "novo" | "vender" | "ler-codigo" | "modulo";

export type Lugar = {
  id: string;
  rotulo: string;
  icone: Icone;
  /** Endereço que o lugar abre. Sem endereço, o lugar abre uma camada (Menu, módulo, «Criar novo», leitor). */
  to?: string;
  /** Parâmetros do endereço (`?novo=1`). */
  busca?: Record<string, string>;
  /** Módulo cujas subcategorias o lugar abre. */
  abre?: string;
  /** Módulo que o lugar representa: nas outras telas dele o lugar fica aceso. */
  modulo?: string;
  acao?: "menu" | "criar" | "ler-codigo";
  destaque?: boolean;
};

// Mesmas chaves de shell/modo-campo.ts, que não roda no Node (importa o roteador); o teste confere que seguem iguais.
export const PERM_VENDER = "vendas.orcamentos.criar|vendas.vendas.criar";
export const PERM_ENTREGAR = "vendas.entregas.editar|vendas.entregas.criar";
const PERM_CONTAR = "estoque.contagens.contar";
const PERM_MEXER_NO_ESTOQUE = "estoque.contagens.contar|estoque.contagens.gerir|estoque.ajustes.criar|estoque.transferencias.criar";

const usaCampo = (can: Pode) => can(PERM_VENDER) || can(PERM_ENTREGAR);
const veFinanceiro = (can: Pode) => can("financeiro.pagar.ver|financeiro.receber.ver");

export function perfilDe({ can, soCampo }: Pessoa): Perfil {
  if (can("*")) return "dono";
  const vende = can(PERM_VENDER);
  const entrega = can(PERM_ENTREGAR);
  if (entrega && !vende && !veFinanceiro(can) && !can(PERM_MEXER_NO_ESTOQUE)) return "entregador";
  // a mesma regra do `ehVendedor`: vende e não vê as vendas dos outros
  if (usaCampo(can) && can("vendas.vendas.ver") && !can("vendas.comissoes.todos")) return "vendedor";
  if (soCampo) return !usaCampo(can) && can(PERM_CONTAR) ? "estoque" : "vendedor";
  if (!vende && !veFinanceiro(can) && can(PERM_MEXER_NO_ESTOQUE) && can("itens.produtos.ver")) return "estoque";
  if (!vende && can("financeiro.pagar.ver") && can("financeiro.receber.ver") && !can("itens.produtos.editar|estoque.ajustes.criar|estoque.compras.criar")) return "financeiro";
  return "outro";
}

const INICIO: Lugar = { id: "inicio", rotulo: "Início", icone: "inicio", to: "/" };
const MENU: Lugar = { id: "menu", rotulo: "Menu", icone: "menu", acao: "menu" };
const LER: Lugar = { id: "ler-codigo", rotulo: "Ler código", icone: "ler-codigo", acao: "ler-codigo", destaque: true };

type Candidato = [Lugar, boolean];
const permitidos = (...candidatos: Candidato[]) => candidatos.filter(([, pode]) => pode).map(([l]) => l);

/** «Hoje» é o dia de quem anda na rua (rota, agenda); sem rota nem agenda, é o Início. */
function primeiroDoCampo({ can, soCampo }: Pessoa): Lugar[] {
  if (can("rotas.visitar|agenda.ver")) return [{ id: "hoje", rotulo: "Hoje", icone: "hoje", to: "/campo/hoje" }];
  return soCampo ? [] : [INICIO];
}

/** Os módulos em que a pessoa mais pode: conta só as telas que pedem permissão; empate segue a ordem do menu. */
export function modulosPrincipais(can: Pode, modulos: readonly Modulo[], quantos = 2): Modulo[] {
  return modulos
    .map((m, ordem) => ({ m, ordem, peso: gruposVisiveis(can, m).reduce((n, g) => n + g.itens.filter((s) => s.perm).length, 0) }))
    .filter((x) => x.peso > 0)
    .sort((a, b) => b.peso - a.peso || a.ordem - b.ordem)
    .slice(0, quantos)
    .sort((a, b) => a.ordem - b.ordem)
    .map((x) => x.m);
}

// ---------- O botão do meio ----------

export type Criacao = { rotulo: string; to: string; perm: string; busca?: Record<string, string> };

/** O que se cria em cada lista (e nas fichas dela); nas outras telas o botão do meio abre «Criar novo». */
export const CRIAR_NA_TELA: readonly (Criacao & { em: string })[] = [
  { em: "/agenda", rotulo: "Novo item", to: "/agenda", busca: { novo: "1" }, perm: "agenda.editar" },
  { em: "/orcamentos", rotulo: "Novo orçamento", to: "/orcamentos/novo", perm: "vendas.orcamentos.criar" },
  { em: "/vendas", rotulo: "Nova venda", to: "/vendas/novo", perm: "vendas.vendas.criar" },
  { em: "/vendas/devolucoes", rotulo: "Nova devolução", to: "/vendas/devolucoes/nova", perm: "vendas.devolucoes.criar" },
  { em: "/cadastros/clientes", rotulo: "Novo cliente", to: "/cadastros/clientes/novo", perm: "cadastros.clientes.criar" },
  { em: "/cadastros/fornecedores", rotulo: "Novo fornecedor", to: "/cadastros/fornecedores/novo", perm: "cadastros.fornecedores.criar" },
  { em: "/itens/produtos", rotulo: "Novo produto", to: "/itens/produtos/novo", perm: "itens.produtos.criar" },
  { em: "/itens/servicos", rotulo: "Novo serviço", to: "/itens/servicos/novo", perm: "itens.servicos.criar" },
  { em: "/financeiro/contas-a-pagar", rotulo: "Nova conta", to: "/financeiro/contas-a-pagar/novo", perm: "financeiro.pagar.criar" },
  { em: "/financeiro/contas-a-receber", rotulo: "Nova conta", to: "/financeiro/contas-a-receber/novo", perm: "financeiro.receber.criar" },
  { em: "/financeiro/boletos", rotulo: "Remessa", to: "/financeiro/boletos/remessa", perm: "financeiro.boletos.exportar" },
  { em: "/estoque/compras-produtos", rotulo: "Nova compra", to: "/estoque/compras-produtos/nova", perm: "estoque.compras.criar" },
  { em: "/estoque/compras-servicos", rotulo: "Nova compra", to: "/estoque/compras-servicos/nova", perm: "estoque.compras.criar" },
  { em: "/estoque/cotacoes", rotulo: "Nova cotação", to: "/estoque/cotacoes/nova", perm: "estoque.cotacoes.criar" },
  { em: "/estoque/ajustes", rotulo: "Novo ajuste", to: "/estoque/ajustes/novo", perm: "estoque.ajustes.criar" },
  { em: "/fiscal/nfe", rotulo: "Nova nota", to: "/fiscal/nfe/novo", perm: "fiscal.notas.criar" },
  { em: "/fiscal/nfse", rotulo: "Nova nota", to: "/fiscal/nfse/novo", perm: "fiscal.nfse.criar" },
];

// a lista e as fichas dela; «/vendas/entregas» não é uma venda
const naLista = (em: string, caminho: string) => caminho === em || (caminho.startsWith(`${em}/`) && /^[0-9a-f]{8}-[0-9a-f-]{27}$/i.test(caminho.slice(em.length + 1)));

export function criacaoDaTela(caminho: string, can: Pode): Criacao | null {
  const achada = CRIAR_NA_TELA.find((c) => naLista(c.em, caminho));
  return achada && can(achada.perm) ? achada : null;
}

/** O botão do meio desta pessoa cria o que está na tela? Para quem tem «Vender» ou «Ler código» ali, não. */
export const barraCriaNaTela = (pessoa: Pessoa) => !pessoa.soCampo && !["vendedor", "entregador", "estoque"].includes(perfilDe(pessoa));

// ---------- A barra ----------

export type Barra = { perfil: Perfil; lugares: Lugar[] };

export type Contexto = {
  pessoa: Pessoa;
  modulos: readonly Modulo[];
  caminho: string;
  /** «Criar novo» tem ao menos uma ação para esta pessoa. */
  podeCriar: boolean;
};

export function barraDe({ pessoa, modulos, caminho, podeCriar }: Contexto): Barra {
  const { can, soCampo } = pessoa;
  const perfil = perfilDe(pessoa);
  const tela = soCampo ? null : criacaoDaTela(caminho, can);
  const criar: Lugar | null = tela
    ? { id: "criar", rotulo: tela.rotulo, icone: "novo", to: tela.to, busca: tela.busca, destaque: true }
    : podeCriar && !soCampo
      ? { id: "criar", rotulo: "Novo", icone: "novo", acao: "criar", destaque: true }
      : null;

  let antes: Lugar[] = [];
  let meio: Lugar | null = criar;
  let depois: Lugar[] = [];

  if (perfil === "vendedor") {
    antes = [
      ...primeiroDoCampo(pessoa),
      ...permitidos([{ id: "clientes", rotulo: "Clientes", icone: "clientes", to: "/cadastros/clientes" }, !soCampo && can("cadastros.clientes.ver")]),
    ];
    // vendedor: sempre «Vender», em qualquer tela
    meio = can(PERM_VENDER) ? { id: "vender", rotulo: "Vender", icone: "vender", to: "/campo", destaque: true } : null;
    depois = permitidos(
      [{ id: "pedidos", rotulo: "Pedidos", icone: "pedidos", to: "/campo/rascunhos" }, can(PERM_VENDER)],
      [{ id: "entregas", rotulo: "Entregas", icone: "entregas", to: "/campo/entregas" }, !can(PERM_VENDER) && can(PERM_ENTREGAR)],
    );
  } else if (perfil === "entregador") {
    antes = [...primeiroDoCampo(pessoa), { id: "entregas", rotulo: "Entregas", icone: "entregas", to: "/campo/entregas" }];
    // «Ler código» consulta o cadastro de produtos, que a conta só de Modo vendedor não alcança
    meio = !soCampo && can("itens.produtos.ver") ? LER : null;
    depois = permitidos([{ id: "clientes", rotulo: "Clientes", icone: "clientes", to: "/cadastros/clientes" }, !soCampo && can("cadastros.clientes.ver")]);
  } else if (perfil === "estoque") {
    antes = permitidos([INICIO, !soCampo], [{ id: "produtos", rotulo: "Produtos", icone: "produtos", to: "/itens/produtos" }, !soCampo && can("itens.produtos.ver")]);
    // «Ler código» consulta o cadastro de produtos, que a conta só de Modo vendedor não alcança
    meio = !soCampo && can("itens.produtos.ver") ? LER : null;
    depois = permitidos([{ id: "contagens", rotulo: "Contagens", icone: "contagens", to: soCampo ? "/campo/contagem" : "/estoque/contagens" }, can("estoque.contagens.ver|estoque.contagens.contar")]);
  } else if (perfil === "financeiro") {
    antes = [INICIO, { id: "a-pagar", rotulo: "A pagar", icone: "a-pagar", to: "/financeiro/contas-a-pagar" }];
    depois = [{ id: "a-receber", rotulo: "A receber", icone: "a-receber", to: "/financeiro/contas-a-receber" }];
  } else if (perfil === "dono") {
    antes = [INICIO, { id: "vendas", rotulo: "Vendas", icone: "vendas", to: "/vendas", modulo: "vendas" }];
    depois = [{ id: "financeiro", rotulo: "Financeiro", icone: "financeiro", abre: "financeiro", modulo: "financeiro" }];
  } else {
    const [a, b] = modulosPrincipais(can, modulos);
    const doModulo = (m: Modulo): Lugar => {
      const telas = itensDe({ grupos: gruposVisiveis(can, m) });
      // módulo de uma tela só abre a tela; os outros abrem as subcategorias
      return { id: m.id, rotulo: m.label, icone: "modulo", modulo: m.id, ...(telas.length === 1 ? { to: telas[0].to } : { abre: m.id }) };
    };
    antes = [INICIO, ...(a ? [doModulo(a)] : [])];
    depois = b ? [doModulo(b)] : [];
  }

  return { perfil, lugares: [...antes, ...(meio ? [meio] : []), ...depois, MENU] };
}

const casa = (base: string, caminho: string) => caminho === base || caminho.startsWith(`${base}/`);

/** Qual lugar está aceso no endereço: o do caminho mais longo que casa; sem nenhum, o Menu. */
export function lugarAtivo(lugares: readonly Lugar[], caminho: string, moduloDaTela?: string): string {
  let melhor = "menu";
  let tamanho = -1;
  for (const l of lugares) {
    if (!l.to || l.destaque) continue;
    const casou = l.to === "/" ? caminho === "/" : casa(l.to, caminho);
    if (casou && l.to.length > tamanho) [melhor, tamanho] = [l.id, l.to.length];
  }
  if (tamanho >= 0) return melhor;
  // tela de um módulo que tem lugar na barra acende o lugar (ex.: DRE acende «Financeiro»)
  return lugares.find((l) => !!l.modulo && l.modulo === moduloDaTela)?.id ?? (caminho === "/campo" ? (lugares.find((l) => l.id === "vender")?.id ?? "menu") : "menu");
}

// ---------- «Criar novo» ----------

export type AcaoCriar = { id: string; rotulo: string; to: string; search?: Record<string, string>; perm: string };

export const CRIAR_NOVO: readonly AcaoCriar[] = [
  { id: "venda", rotulo: "Venda", to: "/vendas/novo", perm: "vendas.vendas.criar" },
  { id: "orcamento", rotulo: "Orçamento", to: "/orcamentos/novo", perm: "vendas.orcamentos.criar" },
  { id: "cliente", rotulo: "Cliente", to: "/cadastros/clientes/novo", perm: "cadastros.clientes.criar" },
  { id: "produto", rotulo: "Produto", to: "/itens/produtos/novo", perm: "itens.produtos.criar" },
  { id: "conta-pagar", rotulo: "Conta a pagar", to: "/financeiro/contas-a-pagar/novo", perm: "financeiro.pagar.criar" },
  { id: "conta-receber", rotulo: "Conta a receber", to: "/financeiro/contas-a-receber/novo", perm: "financeiro.receber.criar" },
  { id: "compra", rotulo: "Compra", to: "/estoque/compras-produtos/nova", perm: "estoque.compras.criar" },
  { id: "nota", rotulo: "Nota fiscal", to: "/fiscal/nfe/novo", perm: "fiscal.notas.criar" },
  { id: "tarefa", rotulo: "Tarefa", to: "/agenda/tarefas", search: { novo: "1" }, perm: "agenda.editar" },
];

/** Os módulos visíveis no Menu: a mesma regra do computador. */
export const modulosDoMenu = (can: Pode, modulos: readonly Modulo[]) => modulos.filter((m) => m.id !== "inicio" && moduloVisivel(can, m));
