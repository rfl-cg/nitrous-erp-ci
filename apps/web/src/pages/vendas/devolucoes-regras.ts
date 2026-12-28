// Regras, consultas e ações compartilhadas de Trocas e Devoluções (computador, tablet e celular — CEL-08).
import { ApiError, type Schemas } from "@nitrous/api-client";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import { msgErro } from "../../lib/erro";
import { cabecalhoIdempotencia, useIntencao } from "../../lib/idempotencia";
import { apiNum, arred, parseNum } from "../../lib/numeros";
import { api } from "../../lib/session";
import { useCodigoGerente } from "../../ui/CodigoGerenteModal";
import { useToast } from "../../ui/ui";

export type VendaParaDevolucao = Schemas["VendaParaDevolucao"];
export type DevolucaoFeita = Schemas["Devolucao"];
export type DevolucaoResumo = Schemas["DevolucaoResumo"];
export type FiltrosDevolucao = { pedido_numero: string; de: string; ate: string; valor_de: string; valor_ate: string; tipo: string };

export const TIPO_DEVOLUCAO = { devolucao: "Devolução", troca: "Troca" } as const;

export const FILTROS_DEVOLUCAO_VAZIOS: FiltrosDevolucao = { pedido_numero: "", de: "", ate: "", valor_de: "", valor_ate: "", tipo: "" };

export function useDevolucaoDetalheQuery(id: string | null) {
  return useQuery({
    queryKey: ["/devolucoes", id],
    enabled: Boolean(id),
    queryFn: () => api.call(api.client.GET("/devolucoes/{id}", { params: { path: { id: id! } } })),
  });
}

export function useDevolucoesListaQuery(busca: string, f: FiltrosDevolucao) {
  return useQuery({
    queryKey: ["/devolucoes", busca, f],
    queryFn: () =>
      api.call(
        api.client.GET("/devolucoes", {
          params: {
            query: {
              q: busca || undefined,
              pedido_numero: Number(f.pedido_numero) || undefined,
              de: f.de || undefined,
              ate: f.ate || undefined,
              valor_de: f.valor_de || undefined,
              valor_ate: f.valor_ate || undefined,
              tipo: (f.tipo || undefined) as "troca" | undefined,
              per_page: 100,
            },
          },
        }),
      ),
    placeholderData: keepPreviousData,
  });
}

export function useDevolucaoAssistente(numeroInicial = "") {
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const [por, setPor] = useState("venda");
  const [tipo, setTipo] = useState<"devolucao" | "troca">("devolucao");
  const [numero, setNumero] = useState(numeroInicial);
  const [serie, setSerie] = useState("");
  const [pedeSerie, setPedeSerie] = useState(false);
  const [venda, setVenda] = useState<VendaParaDevolucao | null>(null);
  const [erro, setErro] = useState("");
  const [qtds, setQtds] = useState<Record<number, string>>({});
  const [destino, setDestino] = useState<"estorno" | "vale">("estorno");
  const [obs, setObs] = useState("");
  const [enviando, setEnviando] = useState(false);
  const [buscando, setBuscando] = useState(false);
  const [feita, setFeita] = useState<DevolucaoFeita | null>(null);
  const intencao = useIntencao();
  const { comGerente, node: gerenteNode } = useCodigoGerente();
  const [abrindo, setAbrindo] = useState(false);

  const sujo = !feita && (numero !== numeroInicial || por !== "venda" || obs !== "" || Object.values(qtds).some((v) => v !== ""));

  const buscar = async (n = numero, t = tipo) => {
    setErro("");
    setBuscando(true);
    try {
      const v = await api.call(
        api.client.GET("/devolucoes/venda", {
          params: { query: { por: por as "venda", numero: n.trim(), ...(por !== "venda" && pedeSerie && serie.trim() ? { serie: serie.trim() } : {}) } },
        }),
      );
      setVenda(v);
      setQtds({});
      setTipo(t);
      setDestino(t === "troca" ? "vale" : "estorno");
      return v;
    } catch (e) {
      setVenda(null);
      setPedeSerie(e instanceof ApiError && "serie" in e.fields);
      setErro(msgErro(e, "Não foi possível buscar a venda"));
      return null;
    } finally {
      setBuscando(false);
    }
  };

  useEffect(() => {
    if (numeroInicial) void buscar(numeroInicial);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- busca o número do link uma vez, na montagem
  }, []);

  const porNota = por !== "venda";
  const linhas = venda?.itens ?? [];
  const estimado = arred(linhas.reduce((s, l) => s + (parseNum(qtds[l.ordem] ?? "") || 0) * (parseNum(l.valor_unit) || 0), 0));
  const escolhidos = linhas.filter((l) => (parseNum(qtds[l.ordem] ?? "") || 0) > 0);
  const trocaTipo = (t: "devolucao" | "troca") => {
    setTipo(t);
    setDestino((d) => (t === "troca" ? "vale" : d));
  };

  const confirmar = async () => {
    if (!venda) return;
    if (escolhidos.length === 0) return setErro("Informe a quantidade de pelo menos um item.");
    setEnviando(true);
    setErro("");
    try {
      const body = {
        pedido_id: venda.pedido_id,
        tipo,
        destino: tipo === "troca" ? ("vale" as const) : destino,
        observacao: obs,
        itens: escolhidos.map((l) => ({ ordem: l.ordem, quantidade: apiNum(qtds[l.ordem]) })),
      };
      const d = await comGerente((codigo_gerente) =>
        intencao(body, (chave) => api.call(api.client.POST("/devolucoes", { params: { header: cabecalhoIdempotencia(chave) }, body: { ...body, codigo_gerente } }))),
      );
      if (!d) return;
      qc.invalidateQueries({ queryKey: ["/devolucoes"] });
      qc.invalidateQueries({ queryKey: ["/vales-compra"] });
      qc.invalidateQueries({ queryKey: ["/vendas"] }); // chave-dinamica: [E.api, query] em vendas/Lista.tsx (E.api = /vendas ou /orcamentos)
      setFeita(d);
    } catch (e) {
      const msg = msgErro(e, "Não foi possível registrar");
      setErro(msg);
      toast(msg, "erro");
    } finally {
      setEnviando(false);
    }
  };

  const abrirVendaNova = async () => {
    if (!feita) return;
    setAbrindo(true);
    try {
      const p = await api.call(api.client.POST("/devolucoes/{id}/venda-nova", { params: { path: { id: feita.id } } }));
      qc.invalidateQueries({ queryKey: ["/vendas"] }); // chave-dinamica: [E.api, query] em vendas/Lista.tsx (E.api = /vendas ou /orcamentos)
      nav({ to: "/vendas/$id/editar", params: { id: p.id } });
    } catch (e) {
      toast(msgErro(e, "Não foi possível abrir a venda nova"), "erro");
      setAbrindo(false);
    }
  };

  return {
    por, setPor, tipo, trocaTipo, numero, setNumero, serie, setSerie, pedeSerie, setPedeSerie,
    venda, setVenda, erro, setErro, qtds, setQtds, destino, setDestino, obs, setObs,
    enviando, buscando, feita, abrindo, sujo, gerenteNode,
    porNota, linhas, estimado, escolhidos, buscar, confirmar, abrirVendaNova,
  };
}
