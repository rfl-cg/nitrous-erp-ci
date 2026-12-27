import { msgErroLocal } from "../../lib/erro";
import { Flask, Trash } from "@phosphor-icons/react";
import type { Schemas } from "@nitrous/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api } from "../../lib/session";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { Button, Spinner, useConfirm, useToast } from "../../ui/ui";
import "./dados-exemplo.css";

type Status = Schemas["StatusDadosExemplo"];
type Contagem = Schemas["ContagemExemplo"];

export const DEX_KEY = ["dados-exemplo"] as const;

const NOMES: [keyof Contagem, string, string][] = [
  ["produtos", "produto", "produtos"], ["clientes", "cliente", "clientes"], ["fornecedores", "fornecedor", "fornecedores"],
  ["vendas", "venda", "vendas"], ["lancamentos", "conta", "contas"],
];

/** «12 produtos, 1 cliente…» só com o que for maior que zero. */
export function resumoContagem(c: Contagem): string {
  return NOMES.filter(([k]) => c[k] > 0).map(([k, um, varios]) => `${c[k]} ${c[k] === 1 ? um : varios}`).join(", ");
}
const total = (c: Contagem) => c.produtos + c.clientes + c.fornecedores + c.vendas + c.lancamentos;

/**
 * «Dados de exemplo em um clique» (DEMO-01): o mesmo bloco serve ao «Configurar o Nitrous» (`/configurar`) e a Configurações → Gerais.
 * Carregar cria clientes, produtos, vendas e contas dos últimos 30 dias, tudo marcado; remover apaga só o que tem a marca e ninguém
 * alterou (o servidor decide e devolve o resumo). Nada sai para fora: não há nota, mensagem nem integração.
 */
export function DadosExemplo({ className = "" }: { className?: string }) {
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [aviso, setAviso] = useState<{ texto: string; impedidos: string[] } | null>(null);
  const status = useQuery({ queryKey: DEX_KEY, queryFn: () => api.call(api.client.GET("/dados-exemplo")) });

  const depois = async (s: Status) => {
    qc.setQueryData(DEX_KEY, s);
    // listas, painel e checklist mudam com os registros: o resto do app relê
    await qc.invalidateQueries({ predicate: (q) => q.queryKey[0] !== DEX_KEY[0] });
  };
  const carregar = useMutation({
    mutationFn: () => api.call(api.client.POST("/dados-exemplo/carregar")),
    onSuccess: async (r) => {
      await depois(r.status);
      const novos = total(r.criados);
      setAviso({ texto: novos > 0 ? `${resumoContagem(r.criados)} carregados.` : "Os dados de exemplo já estavam carregados.", impedidos: [] });
      toast(novos > 0 ? "Dados de exemplo carregados." : "Nenhum dado novo para carregar.");
    },
    onError: (e) => toast(msgErroLocal(e, "Não foi possível carregar os dados de exemplo."), "erro"),
  });
  const remover = useMutation({
    mutationFn: () => api.call(api.client.POST("/dados-exemplo/remover")),
    onSuccess: async (r) => {
      await depois(r.status);
      const partes = [total(r.removidos) > 0 ? `Removidos: ${resumoContagem(r.removidos)}.` : "Nenhum dado removido."];
      if (total(r.mantidos) > 0) partes.push(`Foram mantidos ${resumoContagem(r.mantidos)}, alterados após a carga.`);
      if (total(r.inativados) > 0) partes.push(`Foram inativados ${resumoContagem(r.inativados)}, já utilizados em seus registros.`);
      setAviso({ texto: partes.join(" "), impedidos: r.impedidos });
      toast(r.impedidos.length > 0 ? "Alguns dados de exemplo não puderam ser removidos." : "Dados de exemplo removidos.", r.impedidos.length > 0 ? "erro" : undefined);
    },
    onError: (e) => toast(msgErroLocal(e, "Não foi possível remover os dados de exemplo."), "erro"),
  });

  const s = status.data;
  if (!s) {
    return <div className={`dex ${className}`.trim()} data-testid="dados-exemplo">{estadoDaLista(status, false) === "erro" ? <ErroCarregar q={status} oque="os dados de exemplo" /> : <Spinner />}</div>;
  }
  const ocupado = carregar.isPending || remover.isPending;
  const tirar = async () => {
    const ok = await confirm("Remover os dados de exemplo?", "Serão excluídos apenas os dados de exemplo não alterados. Os alterados são mantidos, e os já utilizados em vendas ou contas são apenas inativados.", "Remover dados de exemplo", true);
    if (ok) remover.mutate();
  };

  return (
    <div className={`dex ${className}`.trim()} data-testid="dados-exemplo" data-carregado={s.carregado ? "sim" : "nao"}>
      <div className="dex-top">
        <span className="dex-ico" aria-hidden="true"><Flask className="ic" /></span>
        <div className="dex-txt">
          <b>Dados de exemplo</b>
          <small>
            {s.em_teste ? "Para conhecer o sistema no período de teste: " : "Para conhecer o sistema sem digitação: "}
            {resumoContagem(s.catalogo)}, com vendas e contas dos últimos 30 dias. Tudo identificado como exemplo, sem nota fiscal e sem envio de mensagens.
          </small>
        </div>
        <span className={`cfg-tag ${s.carregado ? "ok" : "mut"}`} data-testid="dex-estado" role="status">
          {s.carregado ? (s.completo ? "Carregados" : "Carregados em parte") : "Não carregados"}
        </span>
      </div>
      {s.carregado && <p className="dex-conta" data-testid="dex-conta">Há {resumoContagem(s.registros)} de exemplo.</p>}
      <div className="dex-acoes">
        <Button type="button" className="primary" carregando={carregar.isPending} disabled={ocupado && !carregar.isPending} onClick={() => carregar.mutate()} data-testid="dex-carregar">
          <Flask className="ic" />{s.carregado && !s.completo ? "Completar os dados de exemplo" : "Carregar dados de exemplo"}
        </Button>
        <Button type="button" className="ghost" carregando={remover.isPending} disabled={!s.carregado || (ocupado && !remover.isPending)} onClick={() => void tirar()} data-testid="dex-remover"
          title={s.carregado ? undefined : "Não há dados de exemplo para remover"}>
          <Trash className="ic" />Remover dados de exemplo
        </Button>
      </div>
      <div aria-live="polite" data-testid="dex-aviso">
        {aviso && (
          <div className="cfg-note dex-aviso">
            <span>
              {aviso.texto}
              {aviso.impedidos.length > 0 && (
                <>
                  {" "}Não foi possível remover:
                  <ul>{aviso.impedidos.map((m) => <li key={m}>{m}</li>)}</ul>
                </>
              )}
            </span>
          </div>
        )}
      </div>
      {node}
    </div>
  );
}
