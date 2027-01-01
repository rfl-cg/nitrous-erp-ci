// Regras e consultas compartilhadas de «Carteira em risco» (computador/tablet e celular).
import { ehProblema, type Schemas } from "@nitrous/api-client";
import { useMutation } from "@tanstack/react-query";
import { useEstadoDaTela } from "../../lib/estado-da-tela";
import { msgErroSimples } from "../../lib/erro";
import { useFuncionarios, useLojas } from "../../lib/listas-apoio";
import { numeroAte } from "../../lib/numeros";
import { api, useCan } from "../../lib/session";
import { useListaPaginada } from "../../lib/useListaPaginada";
import { useExportacao } from "../../ui/useExportacao";
import { useToast } from "../../ui/ui";

export const POR_PAGINA_CARTEIRA = 25;
export const PADRAO_CARTEIRA = { loja_id: "todas", vendedor_id: "", nivel: "" };
export const MENSAGEM_WHATSAPP_CARTEIRA = "Olá! Podemos ajudar com o seu próximo pedido?";
export const decimalCarteira = (valor: string, casas = 1) => numeroAte(Number(valor), casas);

export const NIVEIS_CARTEIRA: Record<string, { rotulo: string; classe: string }> = {
  atencao: { rotulo: "Atenção", classe: "s-vencer" },
  risco: { rotulo: "Risco", classe: "s-atraso" },
  perdido: { rotulo: "Perdido", classe: "s-atraso" },
};

export const COLUNAS_CARTEIRA = [
  { id: "cliente", label: "Cliente" },
  { id: "nivel", label: "Nível" },
  { id: "ultima_compra", label: "Última compra" },
  { id: "ciclo", label: "Ciclo típico" },
  { id: "valor_em_risco", label: "Valor em risco" },
  { id: "acoes", label: "Ações" },
];

export type OrdenacaoCarteira = { campo: string; ordem: "asc" | "desc" };
export type ResultadoCarteira = Schemas["CarteiraResultado"];
export type ItemCarteira = Schemas["CarteiraItem"];
export type RecompraCarteira = Schemas["RecompraResultado"];

export function useCarteiraRisco() {
  const can = useCan();
  const toast = useToast();
  const { node: exportacaoNode, imprimir, marca } = useExportacao();
  // erro-silencioso: as duas vistas da tela mostram a falha desta consulta (ErroApoio, ErroOpcoes ou ErroCarregar)
  const lojas = useLojas();
  // erro-silencioso: as duas vistas da tela mostram a falha desta consulta (ErroApoio, ErroOpcoes ou ErroCarregar)
  const vendedores = useFuncionarios({ enabled: can("cadastros.funcionarios.ver") });
  const [filtros, setFiltros] = useEstadoDaTela("rel:carteira:filtros", PADRAO_CARTEIRA);
  const [ordem, setOrdem] = useEstadoDaTela<OrdenacaoCarteira>("rel:carteira:ordem", { campo: "valor_em_risco", ordem: "desc" });
  const [refeita, setRefeita] = useEstadoDaTela<RecompraCarteira | null>("rel:carteira:refeita", null);

  const consulta = { ...filtros, sort: ordem.campo as never, order: ordem.ordem, nivel: filtros.nivel as never };
  const resultado = useListaPaginada(
    ["carteira-em-risco", consulta],
    (page, per_page): Promise<ResultadoCarteira> =>
      api.call(api.client.GET("/clientes/carteira-em-risco", { params: { query: { ...consulta, page, per_page } } })),
    { porPagina: POR_PAGINA_CARTEIRA, retry: false },
  );
  const refazer = useMutation({
    mutationFn: (vendaId: string) => api.call(api.client.POST("/vendas/{id}/recompra", { params: { path: { id: vendaId } } })),
    onSuccess: (r) => setRefeita(r),
    onError: (e) => toast(msgErroSimples(e, "Não foi possível refazer o pedido."), "erro"),
  });

  const paginas = resultado.paginas;
  const r = paginas[0];
  const itens = paginas.flatMap((p) => p.itens);
  const resumo = r?.resumo;
  const noLimite = !!r && ehProblema(resultado.error, "aprovacao_necessaria");

  const sair = () => {
    const q = new URLSearchParams({
      loja_id: filtros.loja_id,
      ...(filtros.vendedor_id ? { vendedor_id: filtros.vendedor_id } : {}),
      ...(filtros.nivel ? { situacao: filtros.nivel } : {}),
    });
    void imprimir(`/relatorios/carteira-em-risco/impressao?${q}`, { pedir: `/relatorios/carteira-em-risco/aprovacao?${q}` });
  };
  const nivelAtivo = (n: string) => setFiltros((f) => ({ ...f, nivel: f.nivel === n ? "" : n }));

  return {
    can,
    exportacaoNode,
    marca,
    lojas,
    vendedores,
    filtros,
    setFiltros,
    ordem,
    setOrdem,
    refeita,
    setRefeita,
    resultado,
    refazer,
    r,
    itens,
    resumo,
    noLimite,
    sair,
    nivelAtivo,
  };
}
