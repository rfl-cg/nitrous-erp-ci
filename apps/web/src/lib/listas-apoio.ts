// Listas de apoio (lojas, centros de custo, formas de pagamento, vendedores): um hook só por assunto,
// com a mesma queryKey de sempre, para o cache e as invalidações dos cadastros continuarem valendo.
import { queryOptions, useQuery } from "@tanstack/react-query";
import type { OpcoesAviso } from "./query-client";
import type { ConferirEscolhidos, Recente } from "./recentes";
import { api, useCan } from "./session";

const UM_MINUTO = 60_000;

export const useLojas = (opcoes?: OpcoesAviso) => useQuery({ ...opcoes, queryKey: ["lojas"], queryFn: () => api.call(api.client.GET("/lojas")), staleTime: UM_MINUTO });

// Naturezas de operação e grupos de tributação: as telas do fiscal e as regras fiscais dos itens usam as mesmas consultas.
export const useNaturezas = (lojaId?: string, opcoes?: OpcoesAviso) =>
  useQuery({ ...opcoes, queryKey: ["fiscal-naturezas", lojaId ?? ""], queryFn: () => api.call(api.client.GET("/fiscal/naturezas", { params: { query: { per_page: 500, loja_id: lojaId } } })).then((r) => r.items), staleTime: 30_000 });
export const useGruposTrib = (opcoes?: OpcoesAviso) =>
  useQuery({ ...opcoes, queryKey: ["fiscal-grupos"], queryFn: () => api.call(api.client.GET("/fiscal/tributacoes", { params: { query: { per_page: 500 } } })).then((r) => r.items), staleTime: 30_000 });

// DUP-124: chave e leitura de centros e formas ficam exportadas para quem carrega a lista fora de um gancho
// (o filtro avançado de `relatorios/Relatorio.tsx` usa `queryClient.fetchQuery` com a MESMA chave e `staleTime`,
// então o cadastro é pedido uma vez só e salvar/excluir, que invalida a chave, atualiza os dois).
export const QK_CENTROS = ["centros-custo"] as const;
export const listarCentros = () => api.call(api.client.GET("/centros-custo"));
export const QK_FORMAS = ["formas-pagamento"] as const;
export const listarFormas = () => api.call(api.client.GET("/formas-pagamento"));
export const STALE_LISTAS_APOIO = UM_MINUTO;

export const useCentros = (opcoes?: { retry?: false } & OpcoesAviso) => useQuery({ queryKey: QK_CENTROS, queryFn: listarCentros, staleTime: UM_MINUTO, ...opcoes });

export const useFormas = () => useQuery({ queryKey: QK_FORMAS, queryFn: listarFormas, staleTime: UM_MINUTO });

// DUP-115: a lista de funcionários das telas (vendedor, entregador) sai só daqui, com UMA chave por variante.
// - `ativos: false` (padrão): todos, ativos e inativos (`per_page: 200`), como as telas sempre pediram: comissões e
//   relatórios precisam do vendedor que saiu, e a venda antiga mostra o vendedor dela.
// - `ativos: true`: só os ativos (`per_page: 500`, `ativo=true`), a base de `useFuncionariosOpcoes`.
// As duas chaves ficam sob `["funcionarios"]`, então salvar ou excluir um funcionário (que invalida `["funcionarios"]`) atualiza as duas.
// `enabled` é de quem chama (permissão `cadastros.funcionarios.ver`, filtro presente etc.); o erro, quem chama trata com `ErroOpcoes`.
const consultaFuncionarios = (ativos: boolean) =>
  queryOptions({
    queryKey: ["funcionarios", ativos ? "opcoes" : "todos"],
    queryFn: () =>
      ativos
        ? api.call(api.client.GET("/funcionarios", { params: { query: { per_page: 500, ativo: "true" } } }))
        : api.call(api.client.GET("/funcionarios", { params: { query: { per_page: 200 } } })),
    staleTime: UM_MINUTO,
  });

export function useFuncionarios({ ativos = false, enabled = true }: { ativos?: boolean; enabled?: boolean } = {}) {
  return useQuery({ ...consultaFuncionarios(ativos), enabled });
}

/**
 * UX-29: opções de um seletor de cadastro com situação, «ativos, mais o já escolhido».
 * Registro novo só oferece o que está ativo (o servidor recusa entregador inativo com 422); o registro antigo
 * continua mostrando o que tem (o vendedor que saiu, o centro de custo desligado) e salva sem trocar.
 * `atual` aceita um id ou vários (ex.: os entregadores que já têm caixa configurado).
 */
export function ativosOuAtual<T extends { id: string; ativo?: boolean }>(lista: readonly T[] | undefined, atual?: string | readonly string[] | null): T[] {
  const manter = typeof atual === "string" ? [atual] : (atual ?? []);
  return (lista ?? []).filter((x) => x.ativo || manter.includes(x.id));
}

/** Funcionários ativos já como opções de `Select` (`{ value, label }`). */
export function useFuncionariosOpcoes() {
  return useQuery({ ...consultaFuncionarios(true), select: (d) => d.items.map((f) => ({ value: f.id, label: f.nome })) });
}

/** Total de registros de uma lista (contador das abas de Cadastros e Itens); não pede nada sem a permissão `perm`. */
export function useTotalDaRota(rota: "clientes" | "fornecedores" | "funcionarios" | "transportadoras" | "produtos" | "servicos", perm: string) {
  const can = useCan();
  return useQuery({
    queryKey: ["total", rota],
    enabled: can(perm),
    queryFn: () => api.call(api.client.GET(`/${rota}` as "/clientes", { params: { query: { per_page: 1 } } })),
    staleTime: 30_000,
  }).data?.total;
}

// DUP-264: a busca de clientes e a de transportadoras dos campos de busca, como a de fornecedores abaixo: até 8 resultados pelo `q`.
// `porPagina` só o `NotaForm` muda (6 clientes e 6 fornecedores na mesma lista). A paleta de comandos e a escolha de cliente
// do campo (só ativos, por vendedor, paginada) têm a sua própria chamada. O nome `buscarClientes` já é o de `lib/offline/buscas-api.ts`.
export const buscarClientesCadastro = (termo: string, sinal?: AbortSignal, porPagina = 8) => api.call(api.client.GET("/clientes", { params: { query: { q: termo, per_page: porPagina } }, signal: sinal })).then((r) => r.items);
export const buscarTransportadoras = (termo: string, sinal?: AbortSignal) => api.call(api.client.GET("/transportadoras", { params: { query: { q: termo, per_page: 8 } }, signal: sinal })).then((r) => r.items);

// DUP-190: a busca de fornecedores dos campos de busca (`BuscaSelect`) e do chip «Fornecedor» dos filtros:
// até 8 resultados pelo `q` (nome ou documento). Era escrita igual em 7 chamadas de 6 telas. A paleta de comandos (5 itens) tem a
// sua própria chamada e fica de fora.
export const buscarFornecedores = (termo: string, sinal?: AbortSignal, porPagina = 8) => api.call(api.client.GET("/fornecedores", { params: { query: { q: termo, per_page: porPagina } }, signal: sinal })).then((r) => r.items);

/** Busca de produtos e serviços por nome, código ou leitor (`/itens/sugestoes`): a mesma do `BuscaItem` e do chip de filtro. */
export const buscarItens = (q: string, tipo?: "produto" | "servico", uso?: "compra" | "venda", sinal?: AbortSignal) =>
  api.call(api.client.GET("/itens/sugestoes", { params: { query: { q, limite: 12, ...(uso ? { uso } : {}) } }, signal: sinal })).then((r) => (tipo ? r.filter((s) => s.tipo === tipo) : r));

// Os clientes escolhidos antes, pelo id: pela lista, que não grava «ver» no registro de acesso (LGPD), e no formato da busca do campo.
const clientesPorIds = (ids: string[], sinal?: AbortSignal) =>
  api.call(api.client.GET("/clientes", { params: { query: { ids: ids.join(","), sem_anonimizados: true, per_page: ids.length } }, signal: sinal })).then((r) => r.items);
// Os produtos e serviços escolhidos antes, pelo id, pela própria busca do campo.
const itensPorIds = (ids: string[], sinal?: AbortSignal) => api.call(api.client.GET("/itens/sugestoes", { params: { query: { ids: ids.join(",") } }, signal: sinal }));

/** Os campos de busca de cliente guardam os últimos escolhidos no mesmo lugar e confirmam cada um no cadastro antes de mostrar. */
export const RECENTES_CLIENTE = {
  tipo: "cliente",
  titulo: "Clientes selecionados recentemente",
  de: (p: { id: string; nome: string }): Recente => ({ id: p.id, nome: p.nome }),
  // Abrir o campo vazio não é abrir o cadastro de ninguém. Uma consulta só; quem não vem na resposta foi excluído, anonimizado ou saiu do alcance da pessoa.
  conferir: (async (escolhidos, sinal) => {
    const items = await clientesPorIds(escolhidos.map((r) => r.id), sinal);
    return escolhidos.map(({ id }) => {
      const p = items.find((x) => x.id === id);
      return p ? { id, nome: p.nome } : null;
    });
  }) satisfies ConferirEscolhidos,
  obter: (id: string, sinal?: AbortSignal) => clientesPorIds([id], sinal).then((r) => r[0]),
};

/** O produto ou serviço escolhido antes, pelo id, no formato da busca do campo; `undefined` se não pode mais ser escolhido. */
export const obterItem = (tipo?: "produto" | "servico") => (id: string, sinal?: AbortSignal) =>
  itensPorIds([id], sinal).then((r) => r.find((x) => x.id === id && (!tipo || x.tipo === tipo)));

/**
 * O cadastro de hoje dos produtos e serviços escolhidos antes, numa consulta só pela própria busca do campo (`?ids=`): alcança a
 * variação e quem não vê a lista de produtos, sem o limite das sugestões e sem abrir a ficha de ninguém. `null` (sai dos recentes)
 * para quem não volta (excluído, inativo, passou a ter variações) ou não é do tipo do campo.
 */
export const conferirItens = (tipo?: "produto" | "servico"): ConferirEscolhidos => async (escolhidos, sinal) => {
  const itens = await itensPorIds(escolhidos.map((r) => r.id), sinal);
  return escolhidos.map(({ id }) => {
    const item = itens.find((x) => x.id === id && (!tipo || x.tipo === tipo));
    return item ? { id, nome: item.nome, foto: item.foto_id ?? null, servico: item.tipo === "servico" } : null;
  });
};

export type FornecedorBusca = Awaited<ReturnType<typeof buscarFornecedores>>[number];

/**
 * PERM-17 (custo-58): a empresa oculta o custo desta pessoa? É só a regra de campo (`/eu/campos`), a mesma que a API usa para calar os
 * valores de compra; quem só não tem a permissão de ver custos não muda. Enquanto não chega (ou se falhar) a tela fica como sempre:
 * quem protege é a API, que manda o valor vazio e mantém o gravado quando a tela devolve em branco.
 */
export const useCustoOculto = () =>
  // erro-silencioso: a API já não manda os valores; isto só troca campos vazios por «—»
  useQuery({ queryKey: ["eu-campos"], queryFn: () => api.call(api.client.GET("/eu/campos")), staleTime: UM_MINUTO, retry: false }).data?.campos?.some((c) => c.classe === "custo" && c.modo === "ocultar") ?? false;

