// Regras compartilhadas de Divergências do cadastro fiscal (CEL-15B).
import { useQuery } from "@tanstack/react-query";
import { mesAnterior, mesISO } from "../../lib/datas";
import { useEstadoDaTela, useReiniciarNaTela } from "../../lib/estado-da-tela";
import { doEndereco } from "../../lib/filtro-endereco";
import { useLojas } from "../../lib/listas-apoio";
import { api } from "../../lib/session";
import { useBaixarArquivo } from "../../ui/useBaixarArquivo";

export const ROTA_CORRIGIR_DIVERGENCIA: Record<string, string> = {
  fiscal: "/fiscal/nfe",
  cadastros: "/cadastros/clientes",
  itens: "/itens/produtos",
  compras: "/fiscal/notas-compras",
  financeiro: "/financeiro/contas-a-pagar",
};

const mesPadrao = () => mesAnterior(mesISO(new Date(), null));

export function useDivergenciasFiscais() {
  // erro-silencioso: quem usa o hook exibe ErroApoio
  const lojas = useLojas();
  const { baixar, baixando } = useBaixarArquivo();
  const [mes, setMes] = useEstadoDaTela("fiscal-div:mes", () => doEndereco("competencia") || mesPadrao());
  const [loja, setLoja] = useEstadoDaTela("fiscal-div:loja", () => doEndereco("loja_id") || doEndereco("loja"));
  const [gravidade, setGravidade] = useEstadoDaTela<"todas" | "bloqueante" | "aviso">("fiscal-div:grav", "todas");

  const buscaUrl = typeof window === "undefined" ? "" : window.location.search;
  useReiniciarNaTela("fiscal-div:url", buscaUrl, () => {
    const mUrl = doEndereco("competencia", buscaUrl);
    const lUrl = doEndereco("loja_id", buscaUrl) || doEndereco("loja", buscaUrl);
    if (mUrl) setMes(mUrl);
    if (lUrl) setLoja(lUrl);
  });

  // erro-silencioso: quem usa o hook trata a falha com estadoDaLista + ErroCarregar
  const q = useQuery({
    queryKey: ["divergencias-fiscais", mes, loja],
    retry: false,
    queryFn: () => api.call(api.client.GET("/fiscal/divergencias", { params: { query: { competencia: mes, loja_id: loja || undefined } } })),
  });
  const csv = () => baixar(`/fiscal/divergencias/csv?competencia=${mes}${loja ? `&loja_id=${loja}` : ""}`, { falha: "Não foi possível baixar o CSV." });

  return { lojas, mes, setMes, loja, setLoja, gravidade, setGravidade, q, falhou: q.isError, r: q.data, csv, baixando };
}
