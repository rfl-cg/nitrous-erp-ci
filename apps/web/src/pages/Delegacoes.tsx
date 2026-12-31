import "./fechamento.css";
import "./delegacoes.css";
import type { Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { deInputDataHora, paraInputDataHora } from "../lib/datas";
import { msgErro } from "../lib/erro";
import { dataHoraBR, plural } from "../lib/format";
import { useModoUI } from "../shell/modo-ui";
import { apiNum, numeroAte } from "../lib/numeros";
import { api, useCan, useMe } from "../lib/session";
import { ErroApoio, ErroCarregar, estadoDaLista } from "../ui/ErroCarregar";
import { Empty, Field, Input, Modal, Select, Spinner, Textarea, useConfirm, useToast } from "../ui/ui";
import { useAcaoUnica } from "../ui/useAcaoUnica";
import { Head } from "./Configuracoes";

// PERM-25 (permissoes-v2 §18): delegar parte do próprio acesso a outra pessoa por até 30 dias. A pessoa vê as delegações que deu e as que
// recebeu; quem administra grupos vê as da empresa. A lista de ações oferece só o que a própria pessoa tem e o que se pode delegar.

type Delegacao = Schemas["DelegacaoAcesso"];
const ESTADOS: Record<Delegacao["estado"], string> = { agendada: "Agendada", vigente: "Em vigor", encerrada: "Encerrada", revogada: "Revogada" };
const NAO_DELEGAVEL = /^config\.(grupos|chaves_api|acesso|emergencia)/;
const CHAVE = ["delegacoes"] as const;
// PERM-25b: limites que a delegação pode apertar, conforme as ações escolhidas (o servidor recusa o que passar do delegante).
const LIMITES: { chave: string; rotulo: string; de: (a: string) => boolean }[] = [
  { chave: "alcada.aprovacao_valor_max", rotulo: "Aprovar até (R$)", de: (a) => a === "alcada.aprovar" },
  { chave: "vendas.desconto_pedido_pct", rotulo: "Desconto máximo no pedido (%)", de: (a) => a.startsWith("vendas.") },
  { chave: "financeiro.pagamento_valor", rotulo: "Valor por baixa de pagamento (R$)", de: (a) => a.startsWith("financeiro.") },
];
const textoLimite = (chave: string, v: string) => `${LIMITES.find((l) => l.chave === chave)?.rotulo ?? chave}: ${numeroAte(Number(v), 4)}`;

export function Delegacoes() {
  const toast = useToast();
  const qc = useQueryClient();
  const can = useCan();
  const { confirm, node } = useConfirm();
  const admin = can("config.grupos");
  const meuId = useMe().data?.user_id;
  const [todas, setTodas] = useState(false);
  const [novo, setNovo] = useState(false);
  const lista = useQuery({ queryKey: [...CHAVE, todas], queryFn: () => api.call(api.client.GET("/delegacoes", { params: { query: { todas } } })) });
  const itens = lista.data ?? [];

  const revogar = async (d: Delegacao) => {
    if (!(await confirm("Revogar a delegação?", `${d.para_nome} perde imediatamente o acesso recebido de ${d.de_nome}.`, "Revogar", true))) return;
    try {
      await api.call(api.client.POST("/delegacoes/{id}/revogar", { params: { path: { id: d.id } } }));
      await qc.invalidateQueries({ queryKey: CHAVE });
      toast("Delegação revogada.");
    } catch (e) {
      toast(msgErro(e, "Não foi possível revogar a delegação."), "erro");
    }
  };

  return (
    <div className="fechamento delegacoes" data-testid="delegacoes">
      <Head titulo="Delegação de acesso" />
      <p className="muted">Transfira parte do seu acesso a outra pessoa por até 30 dias. Tudo o que ela fizer por isso fica registrado.</p>
      {lista.isLoading && <Spinner />}
      {estadoDaLista(lista, itens.length === 0) === "erro" && <ErroCarregar q={lista} oque="as delegações" />}
      <div className="fech-acoes">
        <button className="btn primary" onClick={() => setNovo(true)} data-testid="delegacao-nova">Nova delegação</button>
        {admin && (
          <label className="muted del-todas">
            <input type="checkbox" checked={todas} onChange={(e) => setTodas(e.target.checked)} data-testid="delegacao-todas" /> Exibir as de toda a empresa
          </label>
        )}
      </div>
      {estadoDaLista(lista, itens.length === 0) === "vazio" && <Empty title="Nenhuma delegação" text="Durante as férias, delegue a aprovação ou a carteira a quem fará a cobertura." />}
      <ul className="del-lista">
        {itens.map((d) => (
          <li className="del-item" key={d.id} data-testid="delegacao-item">
            <b>
              {d.de_nome} → {d.para_nome} · {ESTADOS[d.estado]}
            </b>
            <small>
              {dataHoraBR(d.inicio)} até {dataHoraBR(d.fim)} · {d.motivo}
            </small>
            <small>{d.acoes.join(", ")}</small>
            {Object.keys(d.limites ?? {}).length > 0 && <small data-testid="delegacao-limites">Limites: {Object.entries(d.limites).map(([c, v]) => textoLimite(c, v)).join(" · ")}</small>}
            {(d.estado === "vigente" || d.estado === "agendada") && (admin || d.de_usuario_id === meuId || d.criada_por === meuId) && (
              <div className="fech-acoes">
                <button className="btn" onClick={() => void revogar(d)} data-testid="delegacao-revogar">
                  Revogar agora
                </button>
              </div>
            )}
          </li>
        ))}
      </ul>
      {novo && <NovaDelegacao aoFechar={() => setNovo(false)} aoCriar={() => void qc.invalidateQueries({ queryKey: CHAVE })} />}
      {node}
    </div>
  );
}

function NovaDelegacao({ aoFechar, aoCriar }: { aoFechar: () => void; aoCriar: () => void }) {
  const toast = useToast();
  const can = useCan();
  const pessoas = useQuery({ queryKey: ["delegacoes-pessoas"], queryFn: () => api.call(api.client.GET("/delegacoes/pessoas")) });
  const catalogo = useQuery({ queryKey: ["permissoes-catalogo"], queryFn: () => api.call(api.client.GET("/permissoes")), staleTime: 300_000 });
  const [para, setPara] = useState("");
  const [acoes, setAcoes] = useState<string[]>([]);
  const [motivo, setMotivo] = useState("");
  const [inicio, setInicio] = useState(() => paraInputDataHora());
  const [fim, setFim] = useState(() => paraInputDataHora(new Date(Date.now() + 7 * 864e5).toISOString()));
  const [limites, setLimites] = useState<Record<string, string>>({});
  const [erro, setErro] = useState("");
  const escolhiveis = LIMITES.filter((l) => acoes.some(l.de));
  // CEL-17A: no celular, delegar (dar acesso) pergunta antes e diz quem recebe
  const celular = useModoUI() === "celular";
  const pergunta = useConfirm();
  const { executar: criar, ocupado } = useAcaoUnica(async () => {
    const quem = (pessoas.data ?? []).find((p) => p.id === para)?.nome ?? "A pessoa selecionada";
    if (celular && !(await pergunta.confirm("Delegar o seu acesso?", `${quem} passa a executar em seu lugar ${plural(acoes.length, "ação", "ações")}, de ${dataHoraBR(deInputDataHora(inicio))} até ${dataHoraBR(deInputDataHora(fim))}.`, "Delegar acesso", false, "Cancelar", true))) return;
    setErro("");
    try {
      await api.call(api.client.POST("/delegacoes", { body: { para_usuario_id: para, acoes, motivo: motivo.trim(), inicio: deInputDataHora(inicio), fim: deInputDataHora(fim), limites: Object.fromEntries(escolhiveis.filter((l) => limites[l.chave]?.trim()).map((l) => [l.chave, apiNum(limites[l.chave])])) } }));
      aoCriar();
      aoFechar();
      toast("Delegação criada.");
    } catch (e) {
      setErro(msgErro(e, "Não foi possível criar a delegação."));
    }
  });
  const modulos = (catalogo.data ?? []).map((m) => ({ ...m, itens: m.itens.filter((i) => !NAO_DELEGAVEL.test(i.chave) && can(i.chave)) })).filter((m) => m.itens.length > 0);
  const alternar = (k: string) => setAcoes((a) => (a.includes(k) ? a.filter((x) => x !== k) : [...a, k]));
  return (
    <Modal open onClose={aoFechar} title="Nova delegação" wide
      footer={<>
        <button className="btn" onClick={aoFechar}>Cancelar</button>
        <button className="btn primary" disabled={ocupado || !para || acoes.length === 0 || motivo.trim().length < 3} aria-busy={ocupado} onClick={() => void criar()} data-testid="delegacao-criar">Delegar</button>
      </>}>
      <ErroApoio consultas={[[pessoas, "as pessoas"], [catalogo, "as permissões"]]} />
      <Field label="Usuário substituto" req>
        <Select value={para} onChange={(e) => setPara(e.target.value)} options={(pessoas.data ?? []).map((p) => ({ value: p.id, label: p.nome }))} placeholder="Selecione a pessoa" aria-label="Usuário substituto" data-testid="delegacao-para" />
      </Field>
      <Field label="Início" req><Input type="datetime-local" value={inicio} onChange={(e) => setInicio(e.target.value)} aria-label="Início" /></Field>
      <Field label="Fim (até 30 dias)" req><Input type="datetime-local" value={fim} onChange={(e) => setFim(e.target.value)} aria-label="Fim" data-testid="delegacao-fim" /></Field>
      <Field label="Motivo" req><Textarea value={motivo} onChange={(e) => setMotivo(e.target.value)} maxLength={300} rows={2} aria-label="Motivo" data-testid="delegacao-motivo" /></Field>
      <p className="muted">Ações permitidas em seu lugar (apenas as que você possui):</p>
      {modulos.map((m) => (
        <fieldset className="del-modulo" key={m.modulo}>
          <legend>{m.modulo}</legend>
          <div className="del-acoes">
            {m.itens.map((i) => (
              <label key={i.chave}>
                <input type="checkbox" checked={acoes.includes(i.chave)} onChange={() => alternar(i.chave)} />
                <span>{i.nome}</span>
              </label>
            ))}
          </div>
        </fieldset>
      ))}
      {escolhiveis.length > 0 && <p className="muted">Limites desta delegação (opcional, nunca maiores que os do delegante; vazio = os mesmos):</p>}
      {escolhiveis.map((l) => (
        <Field key={l.chave} label={l.rotulo}>
          <Input inputMode="decimal" value={limites[l.chave] ?? ""} onChange={(e) => setLimites((m) => ({ ...m, [l.chave]: e.target.value }))} aria-label={l.rotulo} data-testid={`delegacao-limite-${l.chave}`} />
        </Field>
      ))}
      {erro && <p role="alert" className="field-error">{erro}</p>}
      {pergunta.node}
    </Modal>
  );
}
