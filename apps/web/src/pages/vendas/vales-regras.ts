// Regras, consultas e ações compartilhadas de Vale-compras (computador, tablet e celular — CEL-08).
import { ApiError, type Schemas } from "@nitrous/api-client";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { hojeISO, somaDias } from "../../lib/datas";
import { msgErroSimples, temErrosDeCampo } from "../../lib/erro";
import { brl } from "../../lib/format";
import { apiNum } from "../../lib/numeros";
import { api } from "../../lib/session";
import { useConfirm, useToast } from "../../ui/ui";
import { dataBRd } from "./comum";

export type ValeCompra = Schemas["ValeCompra"];

export const SITUACAO_VALE = { ativo: "Com saldo", vencido: "Vencido", usado: "Usado", cancelado: "Cancelado" } as const;
export const TIPO_MOV_VALE = { credito: "Crédito", uso: "Uso na venda", estorno_uso: "Saldo devolvido", cancelamento: "Cancelamento" } as const;
export const valeComSaldo = (v: ValeCompra) => v.situacao === "ativo" || v.situacao === "vencido";
export const valeProrrogavel = (v: ValeCompra) => Boolean(v.validade) && valeComSaldo(v);

export function useValesListaQuery(busca: string, sit: string) {
  return useQuery({
    queryKey: ["/vales-compra", busca, sit],
    queryFn: () => api.call(api.client.GET("/vales-compra", { params: { query: { q: busca || undefined, situacao: (sit || undefined) as ValeCompra["situacao"] | undefined, per_page: 100 } } })),
    placeholderData: keepPreviousData,
  });
}

export function useVerValeQuery(id: string | null) {
  return useQuery({
    queryKey: ["/vales-compra", id],
    queryFn: () => api.call(api.client.GET("/vales-compra/{id}", { params: { path: { id: id! } } })),
    enabled: Boolean(id),
  });
}

export function useCancelarVale() {
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const cancelar = async (v: ValeCompra) => {
    if (!(await confirm(`Cancelar o vale ${v.codigo}?`, `O saldo de ${brl(v.saldo)} será zerado e o vale não poderá mais ser usado. O histórico é mantido.`, "Cancelar vale", true))) return;
    try {
      await api.call(api.client.POST("/vales-compra/{id}/cancelar", { params: { path: { id: v.id } } }));
      qc.invalidateQueries({ queryKey: ["/vales-compra"] });
      toast(`Vale ${v.codigo} cancelado`);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível cancelar"), "erro");
    }
  };
  return { cancelar, node };
}

export function useNovoVale(open: boolean, onClose: () => void) {
  const qc = useQueryClient();
  const toast = useToast();
  const [cliente, setCliente] = useState<{ id: string; nome: string } | null>(null);
  const [valor, setValor] = useState("");
  const [obs, setObs] = useState("");
  const [validade, setValidade] = useState("");
  const [erros, setErros] = useState<Record<string, string>>({});
  const [salvando, setSalvando] = useState(false);
  useEffect(() => {
    if (open) {
      setCliente(null);
      setValor("");
      setObs("");
      setValidade("");
      setErros({});
    }
  }, [open]);
  const salvar = async () => {
    setSalvando(true);
    try {
      const v = await api.call(api.client.POST("/vales-compra", { body: { cliente_id: cliente?.id, valor: apiNum(valor), observacao: obs, validade: validade || undefined } }));
      qc.invalidateQueries({ queryKey: ["/vales-compra"] });
      toast(`Vale ${v.codigo} emitido · ${brl(v.saldo)}`);
      onClose();
    } catch (e) {
      if (e instanceof ApiError && temErrosDeCampo(e)) setErros(e.fields);
      else toast(msgErroSimples(e, "Não foi possível emitir o vale"), "erro");
    } finally {
      setSalvando(false);
    }
  };
  return { cliente, setCliente, valor, setValor, obs, setObs, validade, setValidade, erros, salvando, salvar };
}

export function useProrrogarVale(vale: ValeCompra | null, onClose: () => void) {
  const qc = useQueryClient();
  const toast = useToast();
  const [data, setData] = useState("");
  const [erro, setErro] = useState("");
  const [salvando, setSalvando] = useState(false);
  const amanha = somaDias(hojeISO(), 1);
  const minimo = vale?.validade && vale.situacao !== "vencido" && vale.validade >= amanha ? somaDias(vale.validade, 1) : amanha;
  useEffect(() => {
    if (vale) {
      setData("");
      setErro("");
    }
  }, [vale]);
  const salvar = async () => {
    if (!vale) return;
    setSalvando(true);
    try {
      const v = await api.call(api.client.POST("/vales-compra/{id}/prorrogar", { params: { path: { id: vale.id } }, body: { validade: data } }));
      qc.invalidateQueries({ queryKey: ["/vales-compra"] });
      toast(`Vale ${v.codigo} válido até ${dataBRd(v.validade)}`);
      onClose();
    } catch (e) {
      if (e instanceof ApiError && e.fields.validade) setErro(e.fields.validade);
      else toast(msgErroSimples(e, "Não foi possível prorrogar o vale"), "erro");
    } finally {
      setSalvando(false);
    }
  };
  return { data, setData, erro, salvando, minimo, salvar };
}
