// Regras, consulta e ações compartilhadas de Metas de vendas (computador, tablet e celular — CEL-08).
import { ApiError, type Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { fmtMesAno, mesAnterior, mesISO } from "../../lib/datas";
import { errosDeCampos, msgErro, msgErroSimples } from "../../lib/erro";
import { useEstadoDaTela } from "../../lib/estado-da-tela";
import { numeroPlano } from "../../lib/numeros";
import { api } from "../../lib/session";
import { acaoConflitoDeEdicao } from "../../lib/versao-edicao";
import { useConfirm, useToast } from "../../ui/ui";
import { useAcaoUnica } from "../../ui/useAcaoUnica";

export type MetaVenda = Schemas["MetaVenda"];
export type EdicaoMeta = { id?: string; versao?: string; mes: string; loja_id: string; vendedor_id: string; valor: string };

export const mesAtualMeta = () => mesISO();
export const mesRotuloMeta = (m: string) => {
  const [a, n] = m.split("-").map(Number);
  return fmtMesAno(new Date(a, n - 1, 1));
};
export const valorCampoMeta = (v: string) => numeroPlano(Number(v), 2);

export function useMetasVendaQuery(mes: string, loja: string, ativo: boolean) {
  return useQuery({
    queryKey: ["metas-venda", mes, loja],
    enabled: ativo,
    queryFn: () => api.call(api.client.GET("/metas-venda", { params: { query: { mes, loja_id: loja || undefined } } })),
  });
}

export function useAcoesMetasVenda(mes: string, loja: string, lojaUnicaId: string) {
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [edit, setEdit] = useEstadoDaTela<EdicaoMeta | null>("metas:edicao", null);
  const [erros, setErros] = useEstadoDaTela<Record<string, string>>("metas:erros", {});
  const mesOk = /^\d{4}-\d{2}$/.test(mes);
  const inv = () => qc.invalidateQueries({ queryKey: ["metas-venda"] }).then(() => qc.invalidateQueries({ queryKey: ["painel"] }));

  const abrirNova = () => {
    setErros({});
    setEdit({ mes: mesOk ? mes : mesAtualMeta(), loja_id: loja || lojaUnicaId, vendedor_id: "", valor: "" });
  };
  const abrirEdicao = (m: MetaVenda) => {
    setErros({});
    setEdit({ id: m.id, versao: m.atualizado_em, mes: m.mes, loja_id: m.loja_id, vendedor_id: m.vendedor_id ?? "", valor: valorCampoMeta(m.valor) });
  };
  const salvar = async () => {
    if (!edit) return;
    setErros({});
    const body = { versao: edit.versao, mes: edit.mes, loja_id: edit.loja_id, vendedor_id: edit.vendedor_id || undefined, valor: edit.valor };
    try {
      if (edit.id) await api.call(api.client.PUT("/metas-venda/{id}", { params: { path: { id: edit.id } }, body }));
      else await api.call(api.client.POST("/metas-venda", { body }));
      toast("Meta salva");
      setEdit(null);
      inv();
    } catch (e) {
      if (e instanceof ApiError) {
        const acao = acaoConflitoDeEdicao(e);
        if (acao) toast(e.message, "erro", acao);
        else setErros(errosDeCampos(e, "valor"));
      } else toast(msgErro(e, "Não foi possível salvar."), "erro");
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar);
  const { executar: copiar } = useAcaoUnica(async () => {
    try {
      const r = await api.call(api.client.POST("/metas-venda/copiar", { body: { de: mesAnterior(mes), para: mes } }));
      toast(r.copiadas ? `${r.copiadas} meta${r.copiadas === 1 ? "" : "s"} copiada${r.copiadas === 1 ? "" : "s"} de ${mesRotuloMeta(mesAnterior(mes))}` : "Nada para copiar: o mês anterior não tem metas novas para este mês");
      inv();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível copiar."), "erro");
    }
  });
  const excluir = async (m: MetaVenda) => {
    if (!(await confirm("Excluir esta meta?", "Esta ação não pode ser desfeita.", "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE("/metas-venda/{id}", { params: { path: { id: m.id } } }));
      inv();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
    }
  };

  return { edit, setEdit, erros, mesOk, abrirNova, abrirEdicao, executar, ocupado, copiar, excluir, node };
}
