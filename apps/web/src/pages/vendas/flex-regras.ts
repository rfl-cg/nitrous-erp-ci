// Regras, consultas e ações compartilhadas de Saldo flex (computador, tablet e celular — CEL-08).
import { ApiError, type Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { fmtMesAno, listaMeses } from "../../lib/datas";
import { msgErro, msgErroSimples, temErrosDeCampo } from "../../lib/erro";
import { brl } from "../../lib/format";
import { api } from "../../lib/session";
import { useToast } from "../../ui/ui";

export type FlexSaldo = Schemas["FlexSaldo"];
export type FlexConfig = Schemas["FlexConfig"];

export const TIPOS_FLEX: Record<string, string> = {
  verba_faturamento: "Verba do faturado",
  credito_acima_tabela: "Venda acima da tabela",
  consumo_desconto: "Desconto além do teto",
  ajuste_gestor: "Ajuste do gestor",
};

/** Últimos 6 meses (AAAA-MM), do mês corrente para trás. */
export const ultimosMesesFlex = (): { value: string; label: string }[] =>
  listaMeses(6).map((value) => ({ value, label: fmtMesAno(new Date(Number(value.slice(0, 4)), Number(value.slice(5, 7)) - 1, 1)) }));

export const sinalFlex = (v: string) => (Number(v) > 0 ? "pos" : Number(v) < 0 ? "neg" : "");

export function useFlexConfigQuery() {
  return useQuery({ queryKey: ["flex", "config"], queryFn: () => api.call(api.client.GET("/vendas-flex/config")) });
}

export function useFlexEquipeQuery() {
  return useQuery({ queryKey: ["flex", "saldos"], queryFn: () => api.call(api.client.GET("/vendas-flex/saldos")) });
}

export function useFlexExtratoQuery(funcionario: string, periodo: string) {
  return useQuery({
    queryKey: ["flex", "extrato", funcionario, periodo],
    retry: false,
    queryFn: () => api.call(api.client.GET("/vendas-flex/extrato", { params: { query: { funcionario_id: funcionario || undefined, periodo: periodo || undefined, per_page: 100 } } })),
  });
}

export function useFlexConfigEditor(cfg: FlexConfig) {
  const qc = useQueryClient();
  const toast = useToast();
  const [f, setF] = useState(cfg);
  const [erro, setErro] = useState("");
  useEffect(() => setF(cfg), [cfg]);
  const sujo = f.ativo !== cfg.ativo || f.verba_pct !== cfg.verba_pct || f.credita_acima_tabela !== cfg.credita_acima_tabela || f.ajuste_max !== cfg.ajuste_max;
  const salvar = async () => {
    setErro("");
    try {
      await api.call(api.client.PUT("/vendas-flex/config", { body: f }));
      await qc.invalidateQueries({ queryKey: ["flex"] });
      toast("Configuração do saldo flex salva.");
    } catch (e) {
      setErro(msgErro(e, "Não foi possível salvar."));
    }
  };
  return { f, setF, erro, sujo, salvar };
}

export function useFlexAjuste(saldo: FlexSaldo | null, onClose: () => void) {
  const qc = useQueryClient();
  const toast = useToast();
  const [valor, setValor] = useState("");
  const [motivo, setMotivo] = useState("");
  const [erros, setErros] = useState<Record<string, string>>({});
  const [salvando, setSalvando] = useState(false);
  useEffect(() => {
    if (saldo) {
      setValor("");
      setMotivo("");
      setErros({});
    }
  }, [saldo]);
  const salvar = async () => {
    if (!saldo) return;
    setSalvando(true);
    try {
      const r = await api.call(api.client.POST("/vendas-flex/ajustes", { body: { funcionario_id: saldo.funcionario_id, valor, motivo } }));
      await qc.invalidateQueries({ queryKey: ["flex"] });
      toast(`Saldo de ${r.nome} ajustado: ${brl(r.saldo)}`);
      onClose();
    } catch (e) {
      if (e instanceof ApiError && temErrosDeCampo(e)) setErros(e.fields);
      else toast(msgErroSimples(e, "Não foi possível ajustar o saldo"), "erro");
    } finally {
      setSalvando(false);
    }
  };
  return { valor, setValor, motivo, setMotivo, erros, salvando, salvar };
}
