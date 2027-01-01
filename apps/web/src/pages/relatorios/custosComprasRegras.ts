// Regras e consultas compartilhadas de «Custo em alta» e «Custo defasado» (computador/tablet e celular).
import type { Schemas } from "@nitrous/api-client";
import { useQueryClient } from "@tanstack/react-query";
import { fmtDiaISO } from "../../lib/datas";
import { msgErroSimples } from "../../lib/erro";
import { useEstadoDaTela } from "../../lib/estado-da-tela";
import { useCustoOculto, useLojas } from "../../lib/listas-apoio";
import { numeroCasas } from "../../lib/numeros";
import { api, useCan } from "../../lib/session";
import { useListaPaginada } from "../../lib/useListaPaginada";
import { useExportacao } from "../../ui/useExportacao";
import { useToast } from "../../ui/ui";

export type ResultadoCusto = Schemas["RelatorioResultado"];
export type AcaoCusto = NonNullable<ResultadoCusto["acoes_custo"]>[number];
export type ModoCusto = "subiu" | "defasado";

export const COLUNAS_CUSTO =
  "codigo,produto,loja,situacao,custo_registrado,custo_compra,alta_pct,ultima_compra,compra,dias,orcamentos,impacto_orcamentos,margem_orcamentos,margem_orcamentos_nova,tabelas_abaixo,margem_tabela_nova";
export const POR_PAGINA_CUSTO = 25;
const MOTIVO_PADRAO = "Atualizado pelo custo da última compra";

export const CONFIG_CUSTO = {
  subiu: {
    id: "custo-que-subiu",
    titulo: "Custo em alta",
    filtro: "alta_minima",
    rotulo: "Alta mínima (%)",
    padrao: "5",
    ordem: "alta_pct",
    vazio: "Nenhum produto com a última compra acima do custo cadastrado neste filtro.",
  },
  defasado: {
    id: "custo-defasado",
    titulo: "Custo defasado",
    filtro: "dias_defasado",
    rotulo: "Sem atualização há (dias)",
    padrao: "90",
    ordem: "dias",
    vazio: "Nenhum produto sem custo ou com custo desatualizado neste filtro.",
  },
} as const;

export const numCusto = (v: string, casas = 2) => (v === "" ? "—" : numeroCasas(Number(v), casas));
export const diaCusto = (iso: string) => fmtDiaISO(iso, "—");
export const chaveCusto = (a: Pick<AcaoCusto, "item_id" | "loja_id">) => `${a.item_id}:${a.loja_id}`;
export const SELO_CUSTO: Record<string, string> = { Subiu: "s-cancel", "Sem custo": "s-wait", Defasado: "s-wait" };

export function useCustosCompras(modo: ModoCusto) {
  const cfg = CONFIG_CUSTO[modo];
  const can = useCan();
  const { baixar, baixando, node: exportacaoNode, imprimir, marca } = useExportacao();
  const qc = useQueryClient();
  // erro-silencioso: as duas vistas da tela mostram a falha desta consulta (ErroApoio, ErroOpcoes ou ErroCarregar)
  const lojas = useLojas();

  const k = `rel:custos:${modo}`;
  const inicial = { loja_id: "todas", [cfg.filtro]: cfg.padrao } as Record<string, string>;
  const [filtros, setFiltros] = useEstadoDaTela<Record<string, string>>(`${k}:filtros`, inicial);
  const [rascunho, setRascunho] = useEstadoDaTela<Record<string, string>>(`${k}:rascunho`, inicial);
  const [ordem, setOrdem] = useEstadoDaTela<{ campo: string; ordem: "asc" | "desc" }>(`${k}:ordem`, { campo: cfg.ordem, ordem: "desc" });
  const [marcadosLista, setMarcadosLista] = useEstadoDaTela<AcaoCusto[]>(`${k}:marcados`, []);
  const [alvo, setAlvo] = useEstadoDaTela<AcaoCusto[] | null>(`${k}:alvo`, null);

  const toast = useToast();
  const [motivo, setMotivo] = useEstadoDaTela(`${k}:motivo`, MOTIVO_PADRAO);
  const [tentou, setTentou] = useEstadoDaTela(`${k}:tentou`, false);
  const [salvando, setSalvando] = useEstadoDaTela(`${k}:salvando`, false);

  const marcados = new Map(marcadosLista.map((a) => [chaveCusto(a), a]));
  const setMarcados = (prox: Map<string, AcaoCusto> | ((m: Map<string, AcaoCusto>) => Map<string, AcaoCusto>)) => {
    setMarcadosLista((atual) => {
      const m = new Map(atual.map((a) => [chaveCusto(a), a]));
      const res = typeof prox === "function" ? prox(m) : prox;
      return [...res.values()];
    });
  };

  const consulta = { ...filtros, colunas: COLUNAS_CUSTO, sort: ordem.campo, order: ordem.ordem };
  const resultado = useListaPaginada(
    ["relatorios", cfg.id, consulta],
    (page, per_page): Promise<ResultadoCusto> =>
      api.call(api.client.GET("/relatorios/{id}", { params: { path: { id: cfg.id }, query: { ...consulta, page, per_page } as never } })),
    { porPagina: POR_PAGINA_CUSTO, retry: false },
  );

  const paginas = resultado.paginas;
  const r = paginas[0];
  const mostrados = paginas.reduce((n, p) => n + (p.blocos[0]?.linhas.length ?? 0), 0);
  const custoOculto = useCustoOculto();
  const podeAtualizar = can("estoque.custo.reavaliar") && !custoOculto;
  const linhas = paginas.flatMap((p) => {
    const bloco = p.blocos[0];
    if (!bloco) return [];
    const idx = new Map(bloco.colunas.map((c, i) => [c.id, i]));
    return bloco.linhas.map((l, i) => ({ v: (id: string) => l[idx.get(id) ?? -1] ?? "", acao: p.acoes_custo?.[i], foto: bloco.fotos?.[i] || null }));
  });
  const fotos = new Map(linhas.map((l) => [l.acao?.item_id, l.foto]));

  const aplicar = (f = rascunho) => {
    setFiltros(f);
    setMarcados(new Map());
  };
  const alternar = (a: AcaoCusto) =>
    setMarcados((m) => {
      const n = new Map(m);
      if (n.has(chaveCusto(a))) n.delete(chaveCusto(a));
      else n.set(chaveCusto(a), a);
      return n;
    });
  const atualizaveis = linhas.flatMap((l) => (l.acao?.pode_atualizar ? [l.acao] : []));
  const todos = atualizaveis.length > 0 && atualizaveis.every((a) => marcados.has(chaveCusto(a)));

  const exportar = (formato: "xlsx" | "csv") =>
    baixar(`/relatorios/${cfg.id}/exportar?${new URLSearchParams({ ...filtros, colunas: COLUNAS_CUSTO, formato })}`, { falha: "Não foi possível preparar o arquivo." });

  const sair = () => {
    const q = new URLSearchParams({ ...filtros, colunas: COLUNAS_CUSTO });
    void imprimir(`/relatorios/${cfg.id}/impressao?${q}`, { pedir: `/relatorios/${cfg.id}/aprovacao?${q}` });
  };
  const ordenar = (campo: string) => setOrdem((o) => ({ campo, ordem: o.campo === campo && o.ordem === "desc" ? "asc" : "desc" }));
  const concluirAtualizacao = () => {
    setAlvo(null);
    setMarcados(new Map());
    void qc.invalidateQueries({ queryKey: ["relatorios", cfg.id] });
  };

  /** Cada abertura começa com o motivo padrão e sem erro. */
  const abrirAtualizacao = (lista: AcaoCusto[]) => {
    setMotivo(MOTIVO_PADRAO);
    setTentou(false);
    setAlvo(lista);
  };
  const confirmarAtualizacao = async () => {
    setTentou(true);
    if (!alvo || !motivo.trim() || salvando) return;
    setSalvando(true);
    try {
      await api.call(
        api.client.POST("/custos-estoque/reavaliacoes/lote", {
          body: { motivo: motivo.trim(), itens: alvo.map((a) => ({ item_id: a.item_id, loja_id: a.loja_id, custo: a.custo_sugerido })) },
        }),
      );
      toast(alvo.length === 1 ? "Custo atualizado." : `${alvo.length} custos atualizados.`);
      concluirAtualizacao();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível atualizar agora."), "erro");
    } finally {
      setSalvando(false);
    }
  };

  return {
    cfg,
    motivo,
    setMotivo,
    tentou,
    salvando,
    abrirAtualizacao,
    confirmarAtualizacao,
    baixando,
    exportacaoNode,
    marca,
    lojas,
    filtros,
    rascunho,
    setRascunho,
    ordem,
    setOrdem,
    marcados,
    setMarcados,
    alvo,
    setAlvo,
    resultado,
    r,
    mostrados,
    podeAtualizar,
    linhas,
    fotos,
    aplicar,
    alternar,
    atualizaveis,
    todos,
    exportar,
    sair,
    ordenar,
  };
}
