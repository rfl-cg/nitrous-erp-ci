import { msgErroSimples, temErrosDeCampo } from "../lib/erro";
import "./contabilidade.css";
import { ApiError } from "@nitrous/api-client";
import { Link } from "@tanstack/react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api, useCan } from "../lib/session";
import { Field, Input, Spinner, useConfirm, useToast, Textarea } from "../ui/ui";
import { Anexos } from "../ui/Anexos";
import { CorpoDaLista } from "../ui/CorpoDaLista";
import { AvisoAtualizar, ErroCarregar, ErroOpcoes, estadoDaLista } from "../ui/ErroCarregar";
import { Head } from "./Configuracoes";
import { fmtDataHoraCurta, fmtDiaISO } from "../lib/datas";
import { SemSalvarNoCelular, usePerguntaNoCelular } from "./secoesNoCelular";

const quando = (iso: string) => fmtDataHoraCurta(iso);
const rotuloStatus: Record<string, string> = { convidado: "Convite enviado", conectado: "Conectado", revogado: "Acesso revogado", expirado: "Convite vencido" };

/** Configurações › Contabilidade (CT-01): convite do contador, o que ele pode fazer, atividade e revogação. */
export function Contabilidade() {
  const toast = useToast();
  const qc = useQueryClient();
  const { confirm: confirmar, node: confirmNode } = useConfirm();
  const can = useCan();
  const editar = can("config.contabilidade");
  const envio = usePerguntaNoCelular();
  const vinculo = useQuery({ queryKey: ["contab-vinculo"], queryFn: () => api.call(api.client.GET("/contabilidade/vinculo")) });
  const { data, isPending } = vinculo;
  const atividade = useQuery({ queryKey: ["contab-atividade"], queryFn: () => api.call(api.client.GET("/contabilidade/atividade")), enabled: data?.vinculo?.status === "conectado" });
  const [f, setF] = useState({ nome: "", email: "", telefone: "", mensagem: "" });
  const [erros, setErros] = useState<Record<string, string>>({});
  const [erro, setErro] = useState("");
  const [enviando, setEnviando] = useState(false);
  const [reabrir, setReabrir] = useState({ competencia: "", motivo: "" });
  // Antes de convidar, os escopos são escolhidos no próprio convite (leituras e «Gerar arquivos» vêm ligados).
  const [escopoConvite, setEscopoConvite] = useState<string[] | null>(null);

  const v = data?.vinculo ?? null;
  const ativo = v?.status === "conectado" || v?.status === "convidado";
  const escolhidos = escopoConvite ?? data?.escopos_disponiveis.filter((e) => e.padrao).map((e) => e.chave) ?? [];
  const atualizar = () => Promise.all([qc.invalidateQueries({ queryKey: ["contab-vinculo"] }), qc.invalidateQueries({ queryKey: ["contab-atividade"] })]);

  async function rodar(fn: () => Promise<unknown>, ok: string) {
    setErro("");
    setErros({});
    try {
      await fn();
      await atualizar();
      toast(ok);
    } catch (e) {
      if (e instanceof ApiError) {
        setErros(e.fields);
        setErro(temErrosDeCampo(e) ? "" : e.message);
      } else setErro("Não foi possível concluir.");
    }
  }

  async function enviar(ev: React.FormEvent) {
    ev.preventDefault();
    if (!(await envio.perguntar("Enviar o convite?", `O convite será enviado por e-mail para ${f.email}.`, "Enviar convite"))) return;
    setEnviando(true);
    await rodar(async () => {
      await api.call(api.client.POST("/contabilidade/convites", { body: { nome: f.nome, email: f.email, telefone: f.telefone, mensagem: f.mensagem, escopos: escolhidos } }));
      setF({ nome: "", email: "", telefone: "", mensagem: "" });
    }, "Convite enviado.");
    setEnviando(false);
  }

  const alternar = (chave: string, ligado: boolean) => {
    if (!v || !ativo) {
      setEscopoConvite(ligado ? [...escolhidos, chave] : escolhidos.filter((e) => e !== chave));
      return;
    }
    const novos = ligado ? [...v.escopos, chave] : v.escopos.filter((e) => e !== chave);
    return rodar(() => api.call(api.client.PATCH("/contabilidade/vinculo/escopos", { body: { escopos: novos } })), "Permissões atualizadas.");
  };

  async function revogar() {
    const ok = await confirmar("Revogar o acesso do contador?", "O acesso é encerrado imediatamente, em qualquer sessão aberta. O que já foi baixado permanece com o contador; o histórico de fechamentos permanece com a empresa.", "Revogar acesso", true);
    if (ok) await rodar(() => api.call(api.client.POST("/contabilidade/vinculo/revogar", {})), "Acesso revogado.");
  }

  return (
    <div className="contab-cfg">
      <Head titulo="Contabilidade" />
      <SemSalvarNoCelular sujo={Object.values(f).some((x) => x.trim() !== "")} />
      {confirmNode}
      {envio.node}
      {erro && <div className="ct-erro" role="alert">{erro}</div>}
      {isPending && <Spinner />}
      <AvisoAtualizar q={vinculo} />
      {estadoDaLista(vinculo, false) === "erro" && <ErroCarregar q={vinculo} oque="a contabilidade" />}
      {data && (
        <div className="ct-cols">
          <div className="ct-col">
            {!ativo && editar && (
              <form className="ct-card reveal" onSubmit={enviar} noValidate aria-label="Convidar o contador">
                <h2>Dados do contador</h2>
                {v && <p className="ct-aviso">{rotuloStatus[v.status]}: convide outro quando quiser.</p>}
                <Field label="Nome" req error={erros.nome}><Input value={f.nome} maxLength={120} onChange={(e) => setF({ ...f, nome: e.target.value })} autoComplete="off" /></Field>
                <Field label="E-mail" req error={erros.email}><Input kind="email" type="email" value={f.email} onChange={(e) => setF({ ...f, email: e.target.value })} autoComplete="off" /></Field>
                <Field label="Telefone" error={erros.telefone}><Input kind="telefone" value={f.telefone} onChange={(e) => setF({ ...f, telefone: e.target.value })} /></Field>
                <Field label="Mensagem" error={erros.mensagem}>
                  <Textarea className="input" rows={4} maxLength={1000} value={f.mensagem} onChange={(e) => setF({ ...f, mensagem: e.target.value })} placeholder="Ex.: Olá! Nossa empresa foi conectada ao Nitrous para você baixar o pacote de XML e o SPED do mês." />
                </Field>
                <div className="ct-acoes"><button className="btn primary" type="submit" disabled={enviando || !f.nome.trim() || !f.email.trim()}>Enviar convite</button></div>
              </form>
            )}
            {v && (
              <section className="ct-card reveal" aria-label="Contador">
                <div className="ct-topo">
                  <div>
                    <h2>{v.nome}</h2>
                    <small>{v.email}{v.telefone ? ` · ${v.telefone}` : ""}{v.escritorio ? ` · ${v.escritorio}` : ""}</small>
                  </div>
                  <span className={`ct-selo ${v.status}`} data-testid="contab-status">{rotuloStatus[v.status]}</span>
                </div>
                {v.status === "convidado" && v.convite_expira && <p className="muted">O convite é válido até {quando(v.convite_expira)}. Válido apenas para {v.email}.</p>}
                {v.status === "conectado" && v.aceito_em && <p className="muted">Conectado em {quando(v.aceito_em)}.{v.autxml_cnpj ? ` O CNPJ do escritório (${v.autxml_cnpj}) foi incluído em «XML autorizados» das lojas, para que o escritório baixe as notas no portal nacional.` : ""}</p>}
                {editar && ativo && (
                  <div className="ct-acoes">
                    {v.status === "convidado" && <button className="btn" onClick={async () => { if (await envio.perguntar("Reenviar o convite?", `O convite será enviado novamente para ${v.email}.`, "Reenviar convite")) await rodar(() => api.call(api.client.POST("/contabilidade/convites/reenviar", {})), "Convite reenviado."); }}>Reenviar convite</button>}
                    <button className="btn danger" onClick={revogar}>{v.status === "convidado" ? "Cancelar convite" : "Revogar acesso"}</button>
                  </div>
                )}
              </section>
            )}
            {v?.status === "conectado" && editar && <PendenciasEmpresa />}
            {v?.status === "conectado" && (
              <section className="ct-card reveal" aria-label="Atividade recente do contador">
                <h2>Atividade recente do contador</h2>
                <p className="muted">Tudo o que o contador faz fica na auditoria da empresa.</p>
                <CorpoDaLista
                  q={atividade}
                  oque="a atividade do contador"
                  vazio={!(atividade.data && atividade.data.length > 0) ? <p className="muted">Nenhuma atividade registrada.</p> : null}
                >
                  <ul className="ct-lista">
                    {(atividade.data ?? []).map((a) => (
                      <li key={a.id}><b>{a.acao}</b><small>{a.quem} · {quando(a.criado_em)}</small></li>
                    ))}
                  </ul>
                </CorpoDaLista>
              </section>
            )}
          </div>
          <div className="ct-col">
            <section className="ct-card reveal" aria-label="Integração contábil">
              <h2>Integração contábil</h2>
              <p className="muted">O Nitrous conecta a sua empresa à contabilidade. O contador acessa as informações fiscais e financeiras, baixa o pacote de XML, gera a exportação contábil e o SPED do mês e fecha o período, sem solicitação de arquivos por e-mail. O Nitrous gera os arquivos e nunca os transmite: o contador valida no PVA e transmite com o certificado dele.</p>
              {!v && !editar && <p className="ct-aviso">Sua empresa ainda não está conectada à contabilidade. Solicite ao administrador o envio do convite.</p>}
              {!v && editar && <p className="ct-aviso">Sua empresa ainda não está conectada à contabilidade. Envie o convite ao lado.</p>}
            </section>
            <section className="ct-card reveal" aria-label="Permissões do contador">
              <h2>Permissões do contador</h2>
              <p className="muted">Leituras vêm ativadas; ações exigem a sua autorização. O contador nunca altera vendas, compras, cadastros, usuários, configurações nem o certificado.</p>
              <ul className="ct-escopos">
                {data.escopos_disponiveis.map((e) => {
                  const ligado = v && ativo ? v.escopos.includes(e.chave) : escolhidos.includes(e.chave);
                  return (
                    <li key={e.chave}>
                      <label>
                        <input type="checkbox" checked={ligado} disabled={!editar} onChange={(ev) => alternar(e.chave, ev.target.checked)} data-testid={`escopo-${e.chave}`} />
                        <span><b>{e.nome}</b><small>{e.descricao}{e.acao ? " · ação" : ""}</small></span>
                      </label>
                    </li>
                  );
                })}
              </ul>
            </section>
            {editar && (
              <section className="ct-card reveal" aria-label="Reabrir período">
                <h2>Reabrir um mês fechado</h2>
                <p className="muted">Apenas o mês fechado mais recente. O motivo é enviado por e-mail ao contador e registrado na auditoria.</p>
                <Field label="Mês"><Input type="month" value={reabrir.competencia} onChange={(e) => setReabrir({ ...reabrir, competencia: e.target.value })} /></Field>
                <Field label="Motivo" req><Input value={reabrir.motivo} maxLength={300} onChange={(e) => setReabrir({ ...reabrir, motivo: e.target.value })} /></Field>
                <div className="ct-acoes">
                  <button className="btn" disabled={!reabrir.competencia || reabrir.motivo.trim().length < 3}
                    onClick={() => rodar(async () => { await api.call(api.client.POST("/contabilidade/periodos/reabrir", { body: reabrir })); setReabrir({ competencia: "", motivo: "" }); }, "Período reaberto.")}>
                    Reabrir período
                  </button>
                </div>
              </section>
            )}
          </div>
        </div>
      )}
    </div>
  );
}

/** Pendências com o contador (CT-09): o checklist do mês, com o link de cada tela para corrigir, e a conversa de cada pedido. */
function PendenciasEmpresa() {
  const toast = useToast();
  const qc = useQueryClient();
  const [resposta, setResposta] = useState<Record<string, string>>({});
  const [erro, setErro] = useState("");
  const lista = useQuery({ queryKey: ["contab-pendencias"], queryFn: () => api.call(api.client.GET("/contabilidade/pendencias", { params: { query: { status: "abertas" } } })) });
  const checklist = useQuery({ queryKey: ["contab-checklist"], queryFn: () => api.call(api.client.GET("/contabilidade/checklist", { params: { query: {} } })) });
  const rodar = async (fn: () => Promise<unknown>, ok: string) => {
    setErro("");
    try {
      await fn();
      await Promise.all([qc.invalidateQueries({ queryKey: ["contab-pendencias"] }), qc.invalidateQueries({ queryKey: ["contab-checklist"] })]);
      toast(ok);
    } catch (e) {
      setErro(msgErroSimples(e, "Não foi possível concluir."));
    }
  };
  const pendentes = checklist.data?.itens.filter((i) => i.status !== "ok") ?? [];
  return (
    <section className="ct-card reveal" aria-label="Pendências com o contador" data-testid="contab-pendencias">
      <h2>Pendências com o contador</h2>
      {erro && <div className="ct-erro" role="alert">{erro}</div>}
      <CorpoDaLista
        q={lista}
        oque="as pendências"
        vazio={!(lista.data && lista.data.length > 0) ? <p className="muted">Nenhuma pendência aberta.</p> : null}
      >
        <ul className="ct-lista">
          {(lista.data ?? []).map((p) => (
            <li key={p.id}>
              <b>{p.titulo}{p.bloqueia ? " (impede o SPED e o fechamento)" : ""}</b>
              <small>{[p.referencia, `de ${fmtDiaISO(p.competencia)}`, p.status === "respondida" ? "você respondeu" : "aguardando a sua resposta", `aberta por ${p.criada_por_nome || p.criada_por}`].filter(Boolean).join(" · ")}</small>
              {p.mensagens.map((m) => <small key={m.id}><b>{m.autor_nome || m.autor_tipo}:</b> {m.texto} ({quando(m.criado_em)})</small>)}
              <div className="ct-anexos">
                <Anexos entidade="contab_pendencia" id={p.id} variante="cartao" podeEditar={false} podeEnviar={p.status !== "resolvida"} fonte={{
                  // a lista já vem com os anexos: um pedido só, sem um GET /anexos por pendência
                  itens: p.anexos, cliente: "api", atualizar: () => qc.invalidateQueries({ queryKey: ["contab-pendencias"] }),
                  enviar: (arquivo) => api.upload(`/anexos?entidade=contab_pendencia&entidade_id=${p.id}`, arquivo),
                  caminho: (anexo) => `/anexos/${anexo}`,
                }} />
              </div>
              <div className="ct-acoes">
                <div className="f"><Input aria-label="Responder ao contador" placeholder="Escrever uma resposta" value={resposta[p.id] ?? ""} onChange={(e) => setResposta({ ...resposta, [p.id]: e.target.value })} /></div>
                <button className="btn" disabled={!(resposta[p.id] ?? "").trim()} onClick={() => rodar(async () => { await api.call(api.client.POST("/contabilidade/pendencias/{id}/mensagens", { params: { path: { id: p.id } }, body: { texto: resposta[p.id] } })); setResposta({ ...resposta, [p.id]: "" }); }, "Resposta enviada.")}>Responder</button>
                <button className="btn" onClick={() => rodar(() => api.call(api.client.POST("/contabilidade/pendencias/{id}/resolver", { params: { path: { id: p.id } } })), "Pendência resolvida.")}>Registrar baixa</button>
              </div>
            </li>
          ))}
        </ul>

      </CorpoDaLista>
      <ErroOpcoes q={checklist} oque="pendências do fechamento do mês" />
      {pendentes.length > 0 && (
        <>
          <h3>Pendências para o fechamento do mês</h3>
          <ul className="ct-lista">
            {pendentes.map((i) => (
              <li key={i.codigo}>
                <b>{i.titulo}</b>
                <small>{i.detalhe}</small>
                {i.rota_empresa && <Link className="btn" to={i.rota_empresa as never}>Corrigir</Link>}
              </li>
            ))}
          </ul>
        </>
      )}
    </section>
  );
}
