import { Siren } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { fmtDataHoraAno2 } from "../lib/datas";
import { msgErro } from "../lib/erro";
import { api, useCan, useMe } from "../lib/session";
import { ErroCarregar } from "../ui/ErroCarregar";
import { BotoesPagina } from "../ui/Paginacao";
import { Empty, Field, Input, InputInteiro, Spinner, Textarea, useToast } from "../ui/ui";
import { useAcaoUnica } from "../ui/useAcaoUnica";
import { usePerguntaNoCelular } from "./secoesNoCelular";

// PERM-26: acesso de emergência. «EmergenciaCartao» (de quem pode usar: o dono e quem ele marcou) pede o motivo e o código do aplicativo;
// «EmergenciasAuditoria» (config.seguranca) lista quem usou, o relatório, a revisão de outra pessoa e, para o dono, a escolha de quem pode.

type Item = {
  id: string; usuario_id: string; usuario_nome: string; motivo: string; inicio: string; fim_previsto: string; encerrado_em?: string; encerrado_por?: string;
  revisar_ate: string; revisado_por_nome?: string; revisado_em?: string; revisao?: string; ativa: boolean; revisao_pendente: boolean;
  relatorio?: { requisicoes: number; operacoes: { operacao: string; total: number }[] };
};

export function EmergenciaCartao() {
  const toast = useToast();
  const qc = useQueryClient();
  // erro-silencioso: o cartão só aparece para quem pode; se a consulta falhar, o botão simplesmente não é oferecido
  const q = useQuery({ queryKey: ["emergencia-estado"], queryFn: () => api.call(api.client.GET("/acesso/emergencia/estado")) as Promise<{ pode: boolean; duracao_min: number; atual?: Item }> });
  const [motivo, setMotivo] = useState("");
  const [codigo, setCodigo] = useState("");
  const [erro, setErro] = useState("");
  const { executar: iniciar, ocupado } = useAcaoUnica(async () => {
    setErro("");
    try {
      await api.call(api.client.POST("/acesso/emergencia", { body: { motivo: motivo.trim(), codigo: codigo.trim() } }));
      setMotivo("");
      setCodigo("");
      await qc.invalidateQueries();
      toast("Acesso de emergência ativado. O administrador foi avisado.");
    } catch (e) {
      setErro(msgErro(e, "Não foi possível ativar a emergência."));
    }
  });
  if (!q.data?.pode || q.data.atual) return null;
  return (
    <section className="seg-card reveal" aria-label="Acesso de emergência" data-testid="emergencia-cartao">
      <h3>Acesso de emergência</h3>
      <p className="muted seg-intro">Para quando a política bloqueia a operação e é necessário agir imediatamente. Libera todos os acessos por {q.data.duracao_min} minutos, avisa o administrador, registra cada passo e exige a revisão de outra pessoa. Não se aplica a agentes de IA.</p>
      <form onSubmit={(e) => { e.preventDefault(); void iniciar(); }}>
        <Field label="Motivo (mínimo de 20 caracteres)">
          <Textarea value={motivo} rows={3} maxLength={500} onChange={(e) => setMotivo(e.target.value)} data-testid="emergencia-motivo" />
        </Field>
        <Field label="Código do aplicativo autenticador">
          <Input value={codigo} inputMode="numeric" autoComplete="one-time-code" maxLength={7} onChange={(e) => setCodigo(e.target.value)} data-testid="emergencia-codigo" />
        </Field>
        {erro && <p className="seg-erro" role="alert">{erro}</p>}
        <div className="seg-rodape">
          <button className="btn danger" type="submit" disabled={ocupado || motivo.trim().length < 20 || codigo.trim().length < 6} aria-busy={ocupado} data-testid="emergencia-iniciar">
            Ativar o acesso de emergência
          </button>
        </div>
      </form>
    </section>
  );
}

function Config() {
  const toast = useToast();
  const qc = useQueryClient();
  const q = useQuery({ queryKey: ["emergencia-config"], queryFn: () => api.call(api.client.GET("/acesso/emergencia/config")) as Promise<{ duracao_min: number; pessoas: string[]; dono_id: string }> });
  const { data: me } = useMe();
  const dono = !!me && me.user_id === q.data?.dono_id;
  const podeListar = useCan()("config.grupos");
  const lista = useQuery({ queryKey: ["acesso-pessoas"], queryFn: () => api.call(api.client.GET("/acesso/pessoas")), enabled: dono && podeListar });
  const [min, setMin] = useState<number | null>(null);
  const [pessoas, setPessoas] = useState<string[] | null>(null);
  const pergunta = usePerguntaNoCelular();
  const { executar: salvar, ocupado } = useAcaoUnica(async () => {
    const ids = pessoas ?? q.data?.pessoas ?? [];
    const nomes = ids.map((id) => lista.data?.find((a) => a.id === id)?.nome).filter(Boolean);
    const quem = !ids.length ? "Somente o dono poderá usar o acesso de emergência." : `Além do dono, poderão usar o acesso de emergência: ${nomes.length === ids.length ? nomes.join(", ") : `${ids.length} pessoas`}.`;
    if (!(await pergunta.perguntar("Alterar o acesso de emergência?", `${quem} Duração: ${min ?? q.data?.duracao_min ?? 60} minutos.`, "Alterar emergência"))) return;
    try {
      await api.call(api.client.PUT("/acesso/emergencia/config", { body: { duracao_min: min ?? q.data?.duracao_min ?? 60, pessoas: pessoas ?? q.data?.pessoas ?? [] } }));
      await qc.invalidateQueries({ queryKey: ["emergencia-config"] });
      await qc.invalidateQueries({ queryKey: ["emergencia-estado"] });
      toast("Configuração da emergência salva.");
    } catch (e) {
      toast(msgErro(e, "Não foi possível salvar."));
    }
  });
  if (q.isPending) return <Spinner />;
  if (q.error || !q.data) return <ErroCarregar q={q} oque="a configuração da emergência" />;
  if (!dono) return null;
  if (podeListar && lista.isPending) return <Spinner />;
  if (lista.error) return <ErroCarregar q={lista} oque="as pessoas da empresa" />;
  const marcadas = pessoas ?? q.data.pessoas;
  const candidatos = (lista.data ?? []).filter((a) => a.id !== q.data.dono_id && (a.ativo || marcadas.includes(a.id)));
  return (
    <section className="seg-card reveal" aria-label="Usuários autorizados à emergência">
      {pergunta.node}
      <h3>Usuários autorizados e duração</h3>
      <p className="muted seg-intro">O dono da empresa sempre pode. Somente ele seleciona até 3 pessoas a mais e a duração, de 15 a 240 minutos.</p>
      <Field label="Duração (minutos)">
        <InputInteiro value={min ?? q.data.duracao_min} onChange={setMin} min={15} max={240} aria-label="Duração em minutos" />
      </Field>
      {podeListar && <fieldset className="seg-dest">
        <legend>Também podem usar (no máximo 3)</legend>
        {candidatos.length === 0 && <span className="muted">Nenhuma outra pessoa ativa na empresa.</span>}
        {candidatos.map((a) => (
          <label className="ck" key={a.id}>
            <input type="checkbox" checked={marcadas.includes(a.id)} disabled={!marcadas.includes(a.id) && marcadas.length >= 3}
              onChange={(e) => setPessoas(e.target.checked ? [...marcadas, a.id] : marcadas.filter((x) => x !== a.id))} />
            {a.nome}{!a.ativo && " (inativa)"}
          </label>
        ))}
      </fieldset>}
      <div className="seg-rodape">
        <button className="btn primary" disabled={ocupado} aria-busy={ocupado} onClick={() => void salvar()} data-testid="emergencia-salvar-config">Salvar</button>
      </div>
    </section>
  );
}

function Linha({ it }: { it: Item }) {
  const { data: me } = useMe();
  const toast = useToast();
  const qc = useQueryClient();
  const [texto, setTexto] = useState("");
  const { executar: revisar, ocupado } = useAcaoUnica(async () => {
    try {
      await api.call(api.client.POST("/acesso/emergencia/{id}/revisao", { params: { path: { id: it.id } }, body: { revisao: texto.trim() } }));
      await qc.invalidateQueries({ queryKey: ["emergencias"] });
      toast("Revisão registrada.");
    } catch (e) {
      toast(msgErro(e, "Não foi possível registrar a revisão."));
    }
  });
  return (
    <li className="seg-sessao" data-testid="emergencia-linha" data-pendente={it.revisao_pendente ? "1" : "0"}>
      <div className="seg-sessao-txt">
        <b>
          {it.usuario_nome} · {fmtDataHoraAno2(it.inicio)}
          {it.ativa && <span className="status s-cancel seg-atual">Em andamento</span>}
          {it.revisao_pendente && <span className="status s-wait seg-atual">Revisão pendente</span>}
          {it.revisado_em && <span className="status s-ok seg-atual">Revisada</span>}
        </b>
        <small className="muted">Motivo: {it.motivo}</small>
        {it.relatorio && (
          <small className="muted">
            {it.relatorio.requisicoes} requisições{it.relatorio.operacoes.length ? ` · mais usadas: ${it.relatorio.operacoes.slice(0, 5).map((o) => `${o.operacao} (${o.total})`).join(", ")}` : ""}
          </small>
        )}
        {it.revisado_em && <small className="muted">Revisão de {it.revisado_por_nome}: {it.revisao}</small>}
        {it.revisao_pendente && me && me.user_id !== it.usuario_id && (
          <form onSubmit={(e) => { e.preventDefault(); void revisar(); }}>
            <Field label={`Revisar até ${fmtDataHoraAno2(it.revisar_ate)} (outra pessoa que não usou a emergência)`}>
              <Textarea value={texto} rows={2} maxLength={1000} onChange={(e) => setTexto(e.target.value)} data-testid="emergencia-revisao" />
            </Field>
            <button className="btn" type="submit" disabled={ocupado || texto.trim().length < 20} aria-busy={ocupado}>Registrar revisão</button>
          </form>
        )}
      </div>
    </li>
  );
}

export function EmergenciasAuditoria() {
  const can = useCan();
  const [pagina, setPagina] = useState(1);
  const q = useQuery({ queryKey: ["emergencias", pagina], queryFn: () => api.call(api.client.GET("/acesso/emergencia", { params: { query: { page: pagina, per_page: 10 } } })) as Promise<{ items: Item[]; total: number; per_page: number }> });
  return (
    <section data-testid="emergencias" aria-label="Emergências">
      <p className="muted seg-intro">A cada ativação do acesso de emergência, o administrador é avisado e outra pessoa precisa revisar o que foi feito em até 7 dias.</p>
      <EmergenciaCartao />
      {q.isPending && <Spinner />}
      {q.error && <ErroCarregar q={q} oque="as emergências" />}
      {q.data && q.data.items.length === 0 && <Empty icon={<Siren size={28} />} title="Nenhuma emergência" text="Os usos do acesso de emergência aparecem aqui." />}
      {q.data && q.data.items.length > 0 && (
        <>
          <ul className="seg-sessoes">{q.data.items.map((it) => <Linha key={it.id} it={it} />)}</ul>
          {q.data.total > q.data.per_page && (
            <div className="seg-pag"><BotoesPagina pagina={pagina} total={q.data.total} tamanho={q.data.per_page} paginar={setPagina} /></div>
          )}
        </>
      )}
      {can("config.seguranca") && <Config />}
    </section>
  );
}
