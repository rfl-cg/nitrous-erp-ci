// Regras e consultas compartilhadas de «Retorno sobre investimento» (computador/tablet e celular).
import type { Schemas } from "@nitrous/api-client";
import { useQuery } from "@tanstack/react-query";
import { useEstadoDaTela } from "../../lib/estado-da-tela";
import { brl } from "../../lib/format";
import { useCustoOculto } from "../../lib/listas-apoio";
import { porcentoDecimal } from "../../lib/numeros";
import { api, useCan } from "../../lib/session";
import { estadoDaLista } from "../../ui/ErroCarregar";
import { periodoDoMes } from "../estoque/comum";

export const SECOES_ROI = [
  { tipo: "campanhas", nome: "Campanhas" },
  { tipo: "promocoes", nome: "Promoções" },
  { tipo: "compras", nome: "Compras" },
] as const;

export type TipoROI = (typeof SECOES_ROI)[number]["tipo"];
export type LinhaROI = Schemas["LinhaRelatorioROI"];

export const TAMANHO_ROI = 25;
export const moedaROI = (valor?: string | null) => (valor == null || valor === "" ? "—" : brl(Number(valor)));
export const pctROI = (valor?: string | null) => (valor == null ? "—" : porcentoDecimal(Number(valor)));
export const COLUNAS_ROI: Record<TipoROI, string[]> = {
  campanhas: ["Vendas", "Ticket médio", "Custo por venda"],
  promocoes: ["Lucro anterior", "Lucro extra"],
  compras: ["Recuperado", "A recuperar", "Dias restantes estimados"],
};

export function rotuloBuscaROI(tipo: TipoROI): string {
  if (tipo === "compras") return "Buscar número da compra";
  if (tipo === "promocoes") return "Buscar produto";
  return "Buscar campanha";
}

export function cabecalhosROI(tipo: TipoROI): string[] {
  return [
    SECOES_ROI.find((s) => s.tipo === tipo)!.nome,
    "Receita",
    "Lucro bruto",
    tipo === "promocoes" ? "Desconto" : tipo === "compras" ? "Valor pago" : "Investimento",
    "ROI",
    ...COLUNAS_ROI[tipo],
  ];
}

export function extrasLinhaROI(tipo: TipoROI, l: LinhaROI): (string | number)[] {
  if (tipo === "campanhas") return [l.vendas ?? 0, moedaROI(l.ticket_medio), moedaROI(l.custo_por_venda)];
  if (tipo === "promocoes") return [moedaROI(l.lucro_anterior), moedaROI(l.lucro_extra)];
  return [pctROI(l.recuperado_pct), moedaROI(l.restante), l.dias_retorno ?? "—"];
}

export function useROI() {
  const can = useCan();
  const custoOculto = useCustoOculto();
  const permitidas = SECOES_ROI.filter(
    ({ tipo }) =>
      can("relatorios.custos.ver") &&
      (tipo === "compras"
        ? can("relatorios.estoque.ver") && !custoOculto
        : can("relatorios.vendas.ver") && (tipo !== "campanhas" || can("marketing.campanhas.ver|marketing.campanhas.editar"))),
  );

  const [aba, definirAba] = useEstadoDaTela<TipoROI>("rel:roi:aba", "campanhas");
  const tipo = permitidas.find((s) => s.tipo === aba)?.tipo ?? permitidas[0]?.tipo;
  const [periodo, definirPeriodo] = useEstadoDaTela("rel:roi:periodo", () => periodoDoMes());
  const [busca, buscar] = useEstadoDaTela("rel:roi:busca", "");
  const [pagina, paginar] = useEstadoDaTela("rel:roi:pagina", 1);

  // erro-silencioso: as duas vistas da tela mostram a falha desta consulta (ErroApoio, ErroOpcoes ou ErroCarregar)
  const relatorio = useQuery({
    queryKey: ["relatorio-roi", tipo, periodo.de, periodo.ate, busca, pagina],
    enabled: !!tipo,
    queryFn: () =>
      api.call(
        api.client.GET("/relatorios/roi", {
          params: { query: { tipo: tipo!, de: periodo.de, ate: periodo.ate, q: busca, page: pagina, per_page: TAMANHO_ROI } },
        }),
      ),
  });

  const falhou = estadoDaLista(relatorio, relatorio.data?.total === 0) === "erro";

  return {
    falhou,
    permitidas,
    tipo,
    definirAba,
    periodo,
    definirPeriodo,
    busca,
    buscar,
    pagina,
    paginar,
    relatorio,
  };
}
