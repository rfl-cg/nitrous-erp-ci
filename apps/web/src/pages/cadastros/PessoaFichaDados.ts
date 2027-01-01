// O que a ficha de um cadastro lê e faz, comum à tela do computador e à do celular (CEL-04). O `GET /{rota}/{id}` daqui é o que
// grava o «ver» da LGPD: só a ficha o chama.
import { ApiError } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { msgErroSimples } from "../../lib/erro";
import { useImagemProtegida } from "../../lib/imagem";
import { api, useCan } from "../../lib/session";
import { useAnexos } from "../../ui/Anexos";
import { useConfirm, useToast } from "../../ui/ui";
import { useSaldoAdiantamento } from "../financeiro/AbaterAdiantamento";
import { PAPEIS, type TipoPessoaRota } from "./comum";

export const SEGMENTO_CLASSE: Record<string, string> = { campeoes: "s-ok", fieis: "s-ok", promissores: "s-novo", em_risco: "s-vencer", hibernando: "s-wait", perdidos: "s-atraso" };
export const TIPO_PESSOA_NOME = { PF: "Pessoa física", PJ: "Pessoa jurídica", EX: "Estrangeiro" } as const;
export const CONTRIBUINTE_NOME: Record<number, string> = { 1: "Contribuinte ICMS", 2: "Contribuinte isento", 9: "Não contribuinte" };

const useCadastro = (rota: TipoPessoaRota, id: string) =>
  useQuery({ queryKey: [rota, "item", id], queryFn: () => api.call(api.client.GET(`/${rota}/{id}` as "/clientes/{id}", { params: { path: { id } } })) });

/** Os selos do título: «Em risco» e o segmento RFM, os dois só de clientes e com as permissões dos relatórios. */
const useCarteiraEmRisco = (id: string, ligada: boolean) =>
  useQuery({
    queryKey: ["carteira-risco", id], retry: false, staleTime: 60_000, enabled: ligada,
    queryFn: () => api.call(api.client.GET("/clientes/{id}/carteira-risco", { params: { path: { id } } })),
  });
const useSegmentoRfm = (id: string, ligada: boolean) =>
  useQuery({
    queryKey: ["rfm-cliente", id], retry: false, staleTime: 60_000, enabled: ligada,
    queryFn: () => api.call(api.client.GET("/clientes/{id}/rfm", { params: { path: { id } } })),
  });

export function useFichaPessoa(rota: TipoPessoaRota, id: string) {
  const cfg = PAPEIS[rota];
  const can = useCan();
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  // erro-silencioso: devolve a consulta; a ficha do computador e a do celular mostram o erro
  const p = useCadastro(rota, id);
  const verSelos = rota === "clientes" && can("relatorios.vendas.ver") && can("vendas.vendas.ver");
  // erro-silencioso: só o selo «Em risco» no título; sem ele a ficha segue inteira e o relatório da carteira em risco tem o erro próprio
  const risco = useCarteiraEmRisco(id, verSelos);
  // erro-silencioso: devolve a consulta; a ficha mostra o erro com `ErroSaldoAdiantamento`
  const adiantamento = useSaldoAdiantamento(id, rota === "fornecedores" && can("financeiro.pagar.ver")); // FIN-10: crédito do fornecedor, só leitura
  // erro-silencioso: devolve a consulta; a ficha mostra o erro com `ErroOpcoes`
  const anexos = useAnexos(cfg.papel, id);
  const fotoUrl = useImagemProtegida(p.data?.foto_id ? `/anexos/${p.data.foto_id}` : null).url;
  const [liberando, setLiberando] = useState(false);
  const [erroCodigo, setErroCodigo] = useState<string | undefined>();
  // erro-silencioso: só o selo do segmento RFM no título; sem ele a ficha segue inteira e o relatório «Clientes por RFM» continua no menu.
  const rfm = useSegmentoRfm(id, verSelos);

  const fecharLiberacao = () => {
    setLiberando(false);
    setErroCodigo(undefined);
  };
  // CAD-04: tira o cliente da espera ou do bloqueio; exige o código de gerente (o mesmo do desconto) e grava o histórico
  const liberarVenda = async (codigo: string) => {
    try {
      await api.call(api.client.PUT("/clientes/{id}/situacao-venda", { params: { path: { id } }, body: { situacao: "liberado", codigo_gerente: codigo } }));
      qc.invalidateQueries({ queryKey: [rota] });
      fecharLiberacao();
      toast(`${p.data?.nome ?? "Cliente"} liberado para venda`);
    } catch (e) {
      if (e instanceof ApiError && e.fields.codigo_gerente) return setErroCodigo(e.fields.codigo_gerente);
      toast(msgErroSimples(e, "Não foi possível liberar."), "erro");
    }
  };
  const excluir = async () => {
    const nome = p.data?.nome ?? "";
    if (!(await confirm(`Excluir ${nome}?`, "O cadastro deixa de aparecer nas listas e buscas. O histórico é mantido.", "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE(`/${rota}/{id}` as "/clientes/{id}", { params: { path: { id } } }));
      qc.invalidateQueries({ queryKey: [rota] });
      qc.invalidateQueries({ queryKey: ["total"] });
      toast(`${nome} excluído`);
      nav({ to: `/cadastros/${rota}` });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
    }
  };

  return { p, risco, rfm, adiantamento, anexos, fotoUrl, liberando, setLiberando, erroCodigo, fecharLiberacao, liberarVenda, excluir, confirmacao: node };
}
export type FichaPessoa = ReturnType<typeof useFichaPessoa>;
