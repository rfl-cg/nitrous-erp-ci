import { Check, ChatCircleDots, ListChecks, Plus, Repeat, SkipForward, Stop, Trash, GearSix } from "@phosphor-icons/react";
import { useLinhasComId } from "../../lib/useLinhasComId";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { useFuncionariosOpcoes } from "../../lib/listas-apoio";
import { fmtDiaISO } from "../../lib/datas";
import { digits } from "../../lib/format";
import { msgErroSimples } from "../../lib/erro";
import { api, useCan } from "../../lib/session";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { ErroApoio } from "../../ui/ErroCarregar";
import { Paginacao } from "../../ui/Paginacao";
import { Empty, Field, Input, Select, Sheet, Spinner, useConfirm, useToast } from "../../ui/ui";
import { invalidarCadencias, MOTIVO_ROTULO, PASSO_ICONE, PASSO_ROTULO, PassosResumo, SITUACAO_ROTULO, useModelosCadencia, type InscricaoCad, type ModeloCad } from "../campo/Cadencias";
import "../campo/crm-campo.css";
import "../campo/crm-campo-f3.css";
import "../campo/crm-campo-cadencias.css";
import "./crm-campo-gestor.css";
import { SelectBusca } from "../../ui/SelectBusca";

type Situacao = "ativa" | "concluida" | "parada" | "todas";
const SITUACOES: { value: Situacao; label: string }[] = [{ value: "ativa", label: "Em andamento" }, { value: "concluida", label: "Concluídas" }, { value: "parada", label: "Paradas" }, { value: "todas", label: "Todas" }];
const TIPOS = Object.entries(PASSO_ROTULO).map(([value, label]) => ({ value, label }));
const ALVOS = [{ value: "todos", label: "Cliente, prospecção e oportunidade" }, { value: "cliente", label: "Só clientes" }, { value: "prospeccao", label: "Só prospecções" }, { value: "oportunidade", label: "Só oportunidades" }];

/** Um cartão por inscrição: o passo que falta e as ações. O envio de WhatsApp é sempre confirmado pelo vendedor e só é oferecido com consentimento. */
function CartaoInscricao({ i, destacada, podeMexer }: { i: InscricaoCad; destacada: boolean; podeMexer: boolean }) {
  const toast = useToast();
  const qc = useQueryClient();
  const { confirm, node } = useConfirm();
  const ref = useRef<HTMLLIElement>(null);
  const [texto, setTexto] = useState(i.envio?.texto ?? "");
  useEffect(() => { setTexto(i.envio?.texto ?? ""); }, [i.id, i.passo?.ordem, i.envio?.texto]);
  useEffect(() => { if (destacada) ref.current?.scrollIntoView({ block: "center" }); }, [destacada]);
  const caminho = (acao: "feito" | "pular") => api.call(api.client.POST(`/crm-campo/cadencias/inscricoes/{id}/${acao}` as "/crm-campo/cadencias/inscricoes/{id}/feito", { params: { path: { id: i.id } } }));
  const feito = useMutation({ mutationFn: () => caminho("feito"), onSuccess: () => { toast("Etapa concluída"); invalidarCadencias(qc); }, onError: (e) => toast(msgErroSimples(e), "erro") });
  const pular = useMutation({ mutationFn: () => caminho("pular"), onSuccess: () => { toast("Etapa pulada"); invalidarCadencias(qc); }, onError: (e) => toast(msgErroSimples(e), "erro") });
  const parar = useMutation({
    mutationFn: () => api.call(api.client.POST("/crm-campo/cadencias/inscricoes/{id}/parar", { params: { path: { id: i.id } }, body: {} })),
    onSuccess: () => { toast("Cadência interrompida"); invalidarCadencias(qc); },
    onError: (e) => toast(msgErroSimples(e), "erro"),
  });
  const enviar = useMutation({
    mutationFn: () => api.call(api.client.POST("/crm-campo/cadencias/inscricoes/{id}/enviar", { params: { path: { id: i.id } }, body: { texto: texto.trim() && texto !== i.envio?.texto ? texto.trim() : undefined } })),
    onSuccess: () => { toast("Mensagem na fila de envio"); invalidarCadencias(qc); },
    onError: (e) => toast(msgErroSimples(e), "erro"),
  });
  const ativa = i.situacao === "ativa" && !!i.passo;
  const Ic = i.passo ? PASSO_ICONE[i.passo.tipo] ?? ListChecks : ListChecks;
  const ocupado = feito.isPending || pular.isPending || parar.isPending || enviar.isPending;
  const msg = ativa && i.passo!.tipo === "mensagem";
  return (
    <li ref={ref} className={`cad-card ${ativa && i.passo!.atrasado ? "atras" : ""}`} data-testid="cad-card" data-situacao={i.situacao} data-destacada={destacada ? "1" : "0"} aria-current={destacada ? "true" : undefined}>
      <div className="cad-cab">
        <span><b>{i.contato}</b><small>{i.cadencia} · {i.vendedor}</small></span>
        <span className={`crm-pill ${i.situacao === "ativa" ? "ok" : i.situacao === "parada" ? "w" : ""}`} data-testid="cad-situacao">{SITUACAO_ROTULO[i.situacao]}{i.situacao === "parada" && i.motivo_parada ? ` · ${MOTIVO_ROTULO[i.motivo_parada] ?? i.motivo_parada}` : ""}</span>
      </div>
      {ativa ? (
        <>
          <div className="cad-passo" data-testid="cad-passo">
            <Ic className="ic" aria-hidden="true" />
            <span><b>{i.passo!.titulo}</b> <small>{PASSO_ROTULO[i.passo!.tipo]} · etapa {i.passo!.ordem} de {i.passo!.total} · D+{i.passo!.dias_depois}</small><br /><small className={i.passo!.atrasado ? "venc" : ""}>{i.passo!.atrasado ? "Atrasado desde " : "Para "}{fmtDiaISO(i.passo!.dia)}</small></span>
          </div>
          {!msg && i.passo!.texto && <p className="cad-texto">{i.passo!.texto}</p>}
          {msg && (
            <div className="cad-envio" data-testid="cad-envio">
              {i.envio?.oferecido ? (
                <textarea className="in" rows={3} maxLength={1500} value={texto} onChange={(e) => setTexto(e.target.value)} aria-label={`Mensagem para ${i.contato}`} data-testid="cad-envio-texto" disabled={!podeMexer} />
              ) : (
                <p className="crm-aviso warn" role="status" data-testid="cad-sem-envio"><ChatCircleDots className="ic" /><span>Envio não oferecido: {i.envio?.motivo || "sem consentimento do contato"}. Faça o contato por outro meio e marque a etapa como concluída.</span></p>
              )}
            </div>
          )}
          {podeMexer && (
            <div className="cad-acoes">
              {msg && i.envio?.oferecido && <button type="button" className="btn primary" disabled={ocupado || !texto.trim()} onClick={() => enviar.mutate()} data-testid="cad-enviar"><ChatCircleDots className="ic" />Confirmar envio</button>}
              <button type="button" className={`btn ${msg && i.envio?.oferecido ? "" : "primary"}`} disabled={ocupado} onClick={() => feito.mutate()} data-testid="cad-feito"><Check className="ic" />Concluído</button>
              <button type="button" className="btn" disabled={ocupado} onClick={() => pular.mutate()} data-testid="cad-pular"><SkipForward className="ic" />Pular</button>
              <button type="button" className="btn ghost" disabled={ocupado} onClick={async () => { if (await confirm("Interromper a cadência?", `As etapas pendentes para ${i.contato} deixam de ser lembradas.`, "Interromper cadência", true)) parar.mutate(); }} data-testid="cad-parar"><Stop className="ic" />Parar</button>
            </div>
          )}
        </>
      ) : <p className="crm-vazio">{i.feitos} {i.feitos === 1 ? "etapa concluída" : "etapas concluídas"}{i.pulados ? ` · ${i.pulados} ${i.pulados === 1 ? "pulada" : "puladas"}` : ""}</p>}
      {node}
    </li>
  );
}

type PassoEd = { dias: string; tipo: string; titulo: string; texto: string };
const PASSO_NOVO: PassoEd = { dias: "0", tipo: "ligar", titulo: "", texto: "" };

/** Montar, mudar ou apagar um modelo de cadência (só quem edita o CRM de campo). */
function ModeloSheet({ aberto, onFechar, modelo }: { aberto: boolean; onFechar: () => void; modelo: ModeloCad | null }) {
  const toast = useToast();
  const qc = useQueryClient();
  const { confirm, node } = useConfirm();
  const [nome, setNome] = useState("");
  const [descricao, setDescricao] = useState("");
  const [alvo, setAlvo] = useState("todos");
  const [ativa, setAtiva] = useState(true);
  const [passos, setPassos] = useState<PassoEd[]>([PASSO_NOVO]);
  const idsPassos = useLinhasComId();
  useEffect(() => {
    if (!aberto) return;
    setNome(modelo?.nome ?? ""); setDescricao(modelo?.descricao ?? ""); setAlvo(modelo?.alvo ?? "todos"); setAtiva(modelo?.ativa ?? true);
    setPassos(modelo?.passos.length ? modelo.passos.map((p) => ({ dias: String(p.dias_depois), tipo: p.tipo, titulo: p.titulo, texto: p.texto })) : [PASSO_NOVO]);
  }, [aberto, modelo]);
  const muda = (n: number, p: Partial<PassoEd>) => setPassos((l) => l.map((x, k) => (k === n ? { ...x, ...p } : x)));
  const body = () => ({
    nome: nome.trim(), descricao: descricao.trim() || undefined, alvo: alvo as "todos", ativa,
    passos: passos.map((p) => ({ dias_depois: Math.max(0, Math.min(365, Number(p.dias) || 0)), tipo: p.tipo as "ligar", titulo: p.titulo.trim(), texto: p.texto.trim() || undefined })),
  });
  const salvar = useMutation({
    mutationFn: () => (modelo ? api.call(api.client.PUT("/crm-campo/cadencias/{id}", { params: { path: { id: modelo.id } }, body: body() })) : api.call(api.client.POST("/crm-campo/cadencias", { body: body() }))),
    onSuccess: () => { toast(modelo ? "Cadência salva" : "Cadência criada"); invalidarCadencias(qc); onFechar(); },
    onError: (e) => toast(msgErroSimples(e), "erro"),
  });
  const apagar = useMutation({
    mutationFn: () => api.call(api.client.DELETE("/crm-campo/cadencias/{id}", { params: { path: { id: modelo!.id } } })),
    onSuccess: () => { toast("Cadência excluída"); invalidarCadencias(qc); onFechar(); },
    onError: (e) => toast(msgErroSimples(e), "erro"),
  });
  const pronto = nome.trim().length > 0 && passos.length > 0 && passos.every((p) => p.titulo.trim() && (p.tipo !== "mensagem" || p.texto.trim())) && !salvar.isPending;
  return (
    <Sheet open={aberto} onClose={onFechar} title={modelo ? "Editar cadência" : "Nova cadência"} wide
      footer={<>
        {modelo && <button type="button" className="btn ghost" disabled={apagar.isPending} onClick={async () => { if (await confirm("Excluir a cadência?", "Apenas modelos sem inscrições podem ser excluídos. Com inscrições, desative-o.", "Excluir", true)) apagar.mutate(); }} data-testid="cad-modelo-apagar"><Trash className="ic" />Excluir</button>}
        <button type="button" className="btn" onClick={onFechar}>Cancelar</button>
        <button type="button" className="btn primary" disabled={!pronto} onClick={() => salvar.mutate()} data-testid="cad-modelo-salvar">Salvar</button>
      </>}>
      <div className="op-form" data-testid="cad-modelo-form">
        <Field label="Nome" req><Input value={nome} maxLength={80} placeholder="Ex.: Cliente novo" onChange={(e) => setNome(e.target.value)} data-testid="cad-modelo-nome" /></Field>
        <Field label="Descrição"><Input value={descricao} maxLength={300} onChange={(e) => setDescricao(e.target.value)} /></Field>
        <div className="op-duo">
          <Field label="Serve a"><Select value={alvo} onChange={(e) => setAlvo(e.target.value)} options={ALVOS} aria-label="Serve a" data-testid="cad-modelo-alvo" /></Field>
          <label className="rt-op"><input type="checkbox" checked={ativa} onChange={(e) => setAtiva(e.target.checked)} data-testid="cad-modelo-ativa" /><span>Aceita inscrições novas</span></label>
        </div>
        {passos.map((p, n) => (
          <div className="cad-passo-ed" key={idsPassos.chave(n)} data-testid="cad-passo-ed">
            <header><span>Etapa {n + 1}</span>{passos.length > 1 && <button type="button" className="btn ghost" aria-label={`Remover a etapa ${n + 1}`} onClick={() => setPassos(idsPassos.remover(passos, n))}><Trash className="ic" /></button>}</header>
            <div className="op-duo">
              <Field label="Dias depois do início"><Input kind="inteiro" value={p.dias} onChange={(e) => muda(n, { dias: digits(e.target.value, 3) })} aria-label={`Dias da etapa ${n + 1}`} data-testid="cad-passo-dias" /></Field>
              <Field label="Tipo"><Select value={p.tipo} onChange={(e) => muda(n, { tipo: e.target.value })} options={TIPOS} aria-label={`Tipo da etapa ${n + 1}`} data-testid="cad-passo-tipo" /></Field>
            </div>
            <Field label="Título" req><Input value={p.titulo} maxLength={120} placeholder="Ex.: Ligar para se apresentar" onChange={(e) => muda(n, { titulo: e.target.value })} aria-label={`Título da etapa ${n + 1}`} data-testid="cad-passo-titulo" /></Field>
            <Field label={p.tipo === "mensagem" ? "Texto da mensagem" : "Orientação"} req={p.tipo === "mensagem"} hint={p.tipo === "mensagem" ? "Use {nome} para o primeiro nome. O vendedor confirma antes de enviar." : undefined}>
              <textarea className="in" rows={2} maxLength={1500} value={p.texto} onChange={(e) => muda(n, { texto: e.target.value })} aria-label={`Texto da etapa ${n + 1}`} data-testid="cad-passo-texto" />
            </Field>
          </div>
        ))}
        {passos.length < 30 && <button type="button" className="btn" onClick={() => setPassos((l) => [...l, { ...PASSO_NOVO, dias: String(Math.max(0, ...l.map((x) => Number(x.dias) || 0))) }])} data-testid="cad-passo-novo"><Plus className="ic plus" />Adicionar etapa</button>}
      </div>
      {node}
    </Sheet>
  );
}

/** Lista dos modelos, para o gestor escolher qual editar. */
function ModelosSheet({ aberto, onFechar }: { aberto: boolean; onFechar: () => void }) {
  const q = useModelosCadencia(aberto);
  const [edit, setEdit] = useState<ModeloCad | null | undefined>(undefined);
  return (
    <>
      <Sheet open={aberto && edit === undefined} onClose={onFechar} title="Modelos de cadência" footer={<><button type="button" className="btn" onClick={onFechar}>Fechar</button><button type="button" className="btn primary" onClick={() => setEdit(null)} data-testid="cad-modelo-novo"><Plus className="ic plus" />Nova cadência</button></>}>
        <div className="cad-modelos" data-testid="cad-modelos">
          <ErroApoio consultas={[[q, "as cadências"]]} />
          {q.isLoading ? <Spinner /> : (q.data?.items ?? []).length === 0 ? <p className="crm-vazio">Nenhuma cadência criada. Um exemplo: «Cliente novo» com ligar no D+0, WhatsApp no D+2, visita no D+7 e pós-venda no D+15.</p> : (q.data?.items ?? []).map((m) => (
            <div className="cad-modelo" key={m.id} data-testid="cad-modelo-linha">
              <span><b>{m.nome}</b><small>{m.passos.length} {m.passos.length === 1 ? "etapa" : "etapas"} · {m.inscricoes_ativas} {m.inscricoes_ativas === 1 ? "ativa" : "ativas"}{m.ativa ? "" : " · desativada"}</small><PassosResumo passos={m.passos} /></span>
              <button type="button" className="btn" onClick={() => setEdit(m)} data-testid="cad-modelo-editar">Editar</button>
            </div>
          ))}
        </div>
      </Sheet>
      <ModeloSheet aberto={aberto && edit !== undefined} onFechar={() => setEdit(undefined)} modelo={edit ?? null} />
    </>
  );
}

/** Vendas › CRM de campo › Cadências: as sequências de contato em andamento, com o passo do dia. `?inscricao=` e `?dia=` vêm da Agenda. */
export function CadenciasTab() {
  const can = useCan();
  const gestor = can("rotas.editar");
  const vends = useFuncionariosOpcoes();
  const params = new URLSearchParams(typeof window === "undefined" ? "" : window.location.search);
  const alvo = params.get("inscricao") ?? "";
  const [situacao, setSituacao] = useState<Situacao>("ativa");
  const [vend, setVend] = useState("");
  const [pag, setPag] = useState(1);
  const [modelos, setModelos] = useState(false);
  const lista = useQuery({
    queryKey: ["crm", "cadencias", "inscricoes", situacao, vend, pag],
    queryFn: () => api.call(api.client.GET("/crm-campo/cadencias/inscricoes", { params: { query: { situacao, vendedor_id: vend || undefined, page: pag, per_page: 20 } } })),
  });
  const itens = lista.data?.items ?? [];
  return (
    <div className="crm-g-corpo" data-testid="crm-cadencias-tab">
      <div className="toolbar">
        <Field label="Situação"><Select value={situacao} onChange={(e) => { setSituacao(e.target.value as Situacao); setPag(1); }} options={SITUACOES} aria-label="Situação das cadências" data-testid="cad-situacao-filtro" /></Field>
        {gestor && <Field label="Vendedor"><SelectBusca value={vend} onChange={(e) => { setVend(e.target.value); setPag(1); }} options={vends.data ?? []} placeholder="Todos" aria-label="Vendedor das cadências" data-testid="cad-vendedor" /></Field>}
        {gestor && <button type="button" className="btn" onClick={() => setModelos(true)} data-testid="cad-modelos-abrir"><GearSix className="ic" />Modelos de cadência</button>}
      </div>
      <ErroApoio consultas={[[vends, "os vendedores"]]} />
      <div className="card crm-tabela">
        <CorpoDaLista q={lista} oque="as cadências" vazio={itens.length === 0 ? <Empty icon={<Repeat className="ic lg" />} title={situacao === "ativa" ? "Nenhuma cadência em andamento" : "Nenhuma cadência encontrada"} text="Inscreva um cliente na ficha, no Cliente 360, ou uma oportunidade, para incluir as etapas de contato na sua Agenda." /> : null}>
          <ul className="cad-lista" data-testid="cad-lista">
            {itens.map((i) => <CartaoInscricao key={i.id} i={i} destacada={i.id === alvo} podeMexer={can("rotas.visitar|rotas.editar")} />)}
          </ul>
        </CorpoDaLista>
        <Paginacao pagina={pag} total={lista.data?.total ?? 0} tamanho={20} paginar={setPag} />
      </div>
      <p className="crm-dica">A rotina verifica a cada 15 minutos: a cadência é interrompida quando o cliente faz pedido ou responde, ou quando a oportunidade é ganha ou perdida. Etapa sem andamento há mais de 3 dias é pulada.</p>
      {gestor && <ModelosSheet aberto={modelos} onFechar={() => setModelos(false)} />}
    </div>
  );
}
