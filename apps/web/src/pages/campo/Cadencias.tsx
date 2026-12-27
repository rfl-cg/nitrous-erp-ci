import type { Schemas } from "@nitrous/api-client";
import { ChatCircleDots, MapPin, Phone, ListChecks, Repeat } from "@phosphor-icons/react";
import type { Icon } from "@phosphor-icons/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { fmtDiaISO } from "../../lib/datas";
import { msgErroSimples } from "../../lib/erro";
import { api, useCan } from "../../lib/session";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { Field, Input, Select, Sheet, Spinner, useToast } from "../../ui/ui";
import "./crm-campo.css";
import "./crm-campo-f3.css";
import "./crm-campo-cadencias.css";

/** CRM-G04: peças das cadências de contato, usadas na aba «Cadências» do CRM de campo e na ficha e no Cliente 360 do cliente. */

export type InscricaoCad = Schemas["InscricaoCadencia"];
export type ModeloCad = Schemas["Cadencia"];

export const PASSO_ROTULO: Record<string, string> = { ligar: "Ligar", mensagem: "WhatsApp", visita: "Visita", tarefa: "Tarefa" };
export const PASSO_ICONE: Record<string, Icon> = { ligar: Phone, mensagem: ChatCircleDots, visita: MapPin, tarefa: ListChecks };
export const MOTIVO_ROTULO: Record<string, string> = {
  pedido: "Cliente fez pedido",
  resposta: "Cliente respondeu",
  oportunidade_ganha: "Oportunidade ganha",
  oportunidade_perdida: "Oportunidade perdida",
  encerrada: "Encerrada",
  manual: "Interrompida pelo vendedor",
};
export const SITUACAO_ROTULO: Record<string, string> = { ativa: "Ativa", concluida: "Concluída", parada: "Interrompida" };

export const invalidarCadencias = (qc: ReturnType<typeof useQueryClient>) => void qc.invalidateQueries({ queryKey: ["crm", "cadencias"] });

/** Quem pode aplicar e acompanhar cadências: o vendedor (visitar) e o gestor (editar). */
export const usePodeCadencia = () => useCan()("rotas.visitar|rotas.editar");

export const useModelosCadencia = (enabled = true) =>
  useQuery({
    queryKey: ["crm", "cadencias", "modelos"],
    enabled,
    staleTime: 30_000,
    queryFn: () => api.call(api.client.GET("/crm-campo/cadencias", { params: { query: { per_page: 200 } } })),
  });

type AlvoInsc = { cliente_id?: string; prospeccao_id?: string; oportunidade_id?: string };

/** Escolhe o modelo e o D+0 e inscreve o cliente, a prospecção ou a oportunidade. Repetir devolve a inscrição ativa que já existe. */
export function InscreverCadenciaSheet({ aberto, onFechar, alvo, nome, vendedorId }: { aberto: boolean; onFechar: () => void; alvo: AlvoInsc; nome: string; vendedorId?: string }) {
  const toast = useToast();
  const qc = useQueryClient();
  const modelos = useModelosCadencia(aberto);
  const tipoAlvo = alvo.oportunidade_id ? "oportunidade" : alvo.prospeccao_id ? "prospeccao" : "cliente";
  const lista = (modelos.data?.items ?? []).filter((m) => m.ativa && (m.alvo === "todos" || m.alvo === tipoAlvo));
  const [modelo, setModelo] = useState("");
  const [inicio, setInicio] = useState("");
  useEffect(() => { if (aberto) { setModelo(""); setInicio(""); } }, [aberto]);
  const escolhido = lista.find((m) => m.id === modelo);
  const inscrever = useMutation({
    mutationFn: () => api.call(api.client.POST("/crm-campo/cadencias/inscricoes", { body: { cadencia_id: modelo, ...alvo, vendedor_id: vendedorId || undefined, inicio: inicio || undefined } })),
    onSuccess: (r) => { toast(r.situacao === "ativa" && r.feitos + r.pulados > 0 ? "Já havia uma cadência ativa para este contato" : "Cadência iniciada"); invalidarCadencias(qc); onFechar(); },
    onError: (e) => toast(msgErroSimples(e), "erro"),
  });
  return (
    <Sheet open={aberto} onClose={onFechar} title="Inscrever em cadência"
      footer={<><button type="button" className="btn" onClick={onFechar}>Cancelar</button><button type="button" className="btn primary" disabled={!modelo || inscrever.isPending} onClick={() => inscrever.mutate()} data-testid="cad-inscrever-ok">Iniciar cadência</button></>}>
      <div className="op-form" data-testid="cad-inscrever">
        <ErroOpcoes q={modelos} oque="as cadências" />
        <div className="op-cli"><span><b>{nome}</b><small>{tipoAlvo === "cliente" ? "Cliente" : tipoAlvo === "prospeccao" ? "Prospecção" : "Oportunidade"}</small></span></div>
        {modelos.isLoading ? <Spinner /> : lista.length === 0 ? (
          <p className="crm-vazio" data-testid="cad-sem-modelo">Nenhuma cadência ativa serve a este contato. Solicite ao gestor a criação em em Vendas › CRM de campo › Cadências.</p>
        ) : (
          <>
            <Field label="Cadência" req><Select value={modelo} onChange={(e) => setModelo(e.target.value)} placeholder="Selecione a cadência" options={lista.map((m) => ({ value: m.id, label: `${m.nome} · ${m.passos.length} ${m.passos.length === 1 ? "passo" : "passos"}` }))} aria-label="Cadência" data-testid="cad-modelo" /></Field>
            {escolhido && <PassosResumo passos={escolhido.passos} />}
            <Field label="Começa em" hint="O D+0. Vazio = hoje."><Input kind="data" type="date" value={inicio} onChange={(e) => setInicio(e.target.value)} data-testid="cad-inicio" /></Field>
            <p className="crm-vazio">Nada é enviado automaticamente: o passo de WhatsApp é oferecido apenas com o consentimento do contato e depende da sua confirmação. A cadência é interrompida quando o cliente faz pedido, responde ou a oportunidade é ganha ou perdida.</p>
          </>
        )}
      </div>
    </Sheet>
  );
}

export function PassosResumo({ passos }: { passos: { ordem: number; dias_depois: number; tipo: string; titulo: string }[] }) {
  return (
    <ol className="cad-passos" aria-label="Passos da cadência">
      {passos.map((p) => {
        const Ic = PASSO_ICONE[p.tipo] ?? ListChecks;
        return <li key={p.ordem}><span className="cad-dia num">D+{p.dias_depois}</span><Ic className="ic" aria-hidden="true" /><span>{p.titulo} <small>{PASSO_ROTULO[p.tipo] ?? p.tipo}</small></span></li>;
      })}
    </ol>
  );
}

/** Texto curto do passo que falta numa inscrição. */
export const resumoPasso = (i: InscricaoCad) => (i.passo ? `${PASSO_ROTULO[i.passo.tipo] ?? i.passo.tipo} · ${i.passo.titulo} · ${fmtDiaISO(i.passo.dia)}` : i.situacao === "concluida" ? "Todos os passos concluídos" : MOTIVO_ROTULO[i.motivo_parada] ?? "Interrompida");

/** Botão «Inscrever em cadência» (ficha do cliente e Cliente 360). Só aparece para quem pode e quando há um cliente. */
export function BotaoInscreverCadencia({ clienteId, nome, className = "btn" }: { clienteId: string; nome: string; className?: string }) {
  const pode = usePodeCadencia();
  const [aberto, setAberto] = useState(false);
  if (!pode) return null;
  return (
    <>
      <button type="button" className={className} onClick={() => setAberto(true)} data-testid="cad-inscrever-abrir"><Repeat className="ic" />Inscrever em cadência</button>
      <InscreverCadenciaSheet aberto={aberto} onFechar={() => setAberto(false)} alvo={{ cliente_id: clienteId }} nome={nome} />
    </>
  );
}

/** Bloco «Cadências» do Cliente 360: as inscrições ativas do cliente e o botão para inscrever. Sem sinal ou sem permissão, não aparece. */
export function CadenciasDoCliente({ clienteId, nome }: { clienteId: string; nome: string }) {
  const pode = usePodeCadencia();
  const q = useQuery({
    queryKey: ["crm", "cadencias", "cliente", clienteId],
    enabled: pode,
    retry: false,
    staleTime: 30_000,
    queryFn: () => api.call(api.client.GET("/crm-campo/cadencias/inscricoes", { params: { query: { cliente_id: clienteId, situacao: "ativa", per_page: 20 } } })),
  });
  if (!pode || q.isError) return null;
  const itens = q.data?.items ?? [];
  return (
    <section className="crm-bloco" data-testid="crm-cadencias">
      <h3><span><Repeat className="ic" /> Cadências</span><small>{itens.length ? `${itens.length} ativa${itens.length === 1 ? "" : "s"}` : ""}</small></h3>
      {q.isLoading ? <Spinner /> : itens.length === 0 ? <p className="crm-vazio">Nenhuma cadência em andamento com este cliente.</p> : (
        <ul className="crm-itens">
          {itens.map((i) => <li key={i.id} data-testid="crm-cadencia-ativa"><span><b>{i.cadencia}</b><small className={i.passo?.atrasado ? "venc" : ""}>{resumoPasso(i)}</small></span></li>)}
        </ul>
      )}
      <BotaoInscreverCadencia clienteId={clienteId} nome={nome} />
    </section>
  );
}
