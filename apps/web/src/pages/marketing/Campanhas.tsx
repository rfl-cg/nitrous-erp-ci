import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { Schemas } from "@nitrous/api-client";
import { useCallback, useRef, useState, type ComponentType } from "react";
import { brl } from "../../lib/format";
import { porcentagem } from "../../lib/numeros";
import { api, useCan } from "../../lib/session";
import { Link } from "@tanstack/react-router";
import { Empty, Field, Input, Select, Spinner, useConfirm, useToast } from "../../ui/ui";
import { AvisoAtualizar, ErroCarregar, ErroOpcoes, estadoDaLista } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { FUSO_BRASILIA, dataCurta, deInputDataHora, fmtDataHoraCurta, fmtDataHoraSeg, paraInputDataHora } from "../../lib/datas";
import { useLojas } from "../../lib/listas-apoio";
import { BotoesPagina } from "../../ui/Paginacao";
import { LinkPublico } from "../../ui/LinkPublico";

const POR_PAGINA = 15; // campanhas
const POR_PAGINA_DEST = 20; // destinatários do relatório

type Campanha = Schemas["CampanhaMarketing"];
type Rascunho = Schemas["SalvarCampanhaMarketing"];
type Bloco = Schemas["BlocoCampanhaMarketing"];
type Publico = Schemas["CondicoesPublicoMarketing"];
type PublicoEditor = ComponentType<{ inicial?: Publico; selecionar?: (p: Publico) => void; atualizar?: (p: Publico) => void }>;
const base = "/marketing/campanhas";
const etapas = ["Público", "Conteúdo", "Envio", "Revisão"];
const situacoes = {
  rascunho: "Rascunho", agendada: "Agendada", enviando: "Enviando", pausada: "Pausada", enviada: "Enviada", cancelada: "Cancelada",
};
const tipos: { value: Bloco["tipo"]; label: string }[] = [
  { value: "logo", label: "Logomarca" }, { value: "titulo", label: "Título" }, { value: "texto", label: "Texto" },
  { value: "imagem", label: "Imagem" }, { value: "produtos", label: "Produtos" }, { value: "botao", label: "Botão" },
  { value: "divisor", label: "Divisor" }, { value: "espaco", label: "Espaço" },
];
const nova = (): Rascunho => ({ nome: "", assunto: "", combinar: "e", condicoes: [], blocos: [] });

export function Campanhas({ Publico }: { Publico: PublicoEditor }) {
  const can = useCan();
  const [busca, setBusca] = useState("");
  const [situacao, setSituacao] = useState<keyof typeof situacoes | "">("");
  const [pagina, setPagina] = useState(1);
  const [periodo, setPeriodo] = useState("90");
  const [somenteFila, setSomenteFila] = useState(false);
  const [edicao, setEdicao] = useState<Rascunho & { id?: string }>();
  const [relatorio, setRelatorio] = useState<Campanha>();
  const resumo = useQuery({
    queryKey: ["mk-campanhas", "resumo"], refetchInterval: 5000,
    queryFn: () => api.call(api.client.GET("/marketing/campanhas/resumo")),
  });
  const lista = useQuery({
    queryKey: ["mk-campanhas", busca, situacao, periodo, pagina], refetchInterval: 5000,
    queryFn: () => api.call(api.client.GET(base, { params: { query: { q: busca, situacao: situacao || undefined, page: pagina, per_page: POR_PAGINA, order: "desc", desde: periodo ? new Date(Date.now() - Number(periodo) * 86400000).toISOString() : undefined } } })),
  });
  if (edicao) return <Editor Publico={Publico} inicial={edicao} fechar={() => setEdicao(undefined)} />;
  if (relatorio) return <Relatorio campanha={relatorio} fechar={() => setRelatorio(undefined)} />;
  return <>
    <header className="mk-cabecalho">
      <h1>Promoções por e-mail</h1>
      <div className="mk-actions">
        {can("marketing.bloqueios.ver|marketing.bloqueios.editar") && <Link className="btn" to="/marketing/bloqueios">Descadastros</Link>}
        {can("marketing.promocoes.editar") && <button className="btn primary" onClick={() => setEdicao(nova())}>Nova promoção</button>}
      </div>
    </header>
    {/* ROB-77: sem isto a cota sumia calada quando a leitura falhava; a falha de uma atualização (a cada 5 s) com a cota na tela só avisa */}
    <ErroOpcoes q={resumo} oque="a cota de envios" />
    <AvisoAtualizar q={resumo} />
    {resumo.data && <section className="mk-panel mk-campanhas" aria-label="Cota da plataforma">
      <div className="mk-cabecalho">
        <div><strong>Envios de hoje: {resumo.data.envios_hoje} de {resumo.data.limite_diario}</strong>
          <div>Brevo · {resumo.data.reserva_sistema} reservados para e-mails do sistema · {resumo.data.na_fila} na fila da empresa</div>
        </div>
        <button className="btn" aria-pressed={somenteFila} onClick={() => {
          setSomenteFila(!somenteFila); setSituacao(somenteFila ? "" : "enviando"); setPagina(1);
        }}>{somenteFila ? "Ver todas" : "Ver fila"}</button>
      </div>
      <progress max={resumo.data.limite_diario} value={resumo.data.envios_hoje} aria-label="Cota diária utilizada" />
      <dl className="mk-metricas">
        <div><dt>Enviados (30 dias)</dt><dd>{resumo.data.enviados}</dd></div>
        <div><dt>Entregues</dt><dd>{percentual(resumo.data.entregues, resumo.data.enviados)}</dd></div>
        <div><dt>Abertos (estimado)</dt><dd>{percentual(resumo.data.abertos, resumo.data.entregues)}</dd></div>
        <div><dt>Cliques</dt><dd>{percentual(resumo.data.cliques, resumo.data.entregues)}</dd></div>
        <div><dt>Descadastros</dt><dd>{resumo.data.descadastros}</dd></div>
      </dl>
    </section>}
    <section className="mk-panel mk-campanhas">
      <h2>Campanhas</h2>
      {resumo.data?.pausa_motivo && <p role="status"><strong>Envios pausados pela plataforma.</strong>{" "}
        {resumo.data.pausa_motivo}{resumo.data.pausa_ate && ` Nova tentativa a partir de ${fmtDataHoraSeg(resumo.data.pausa_ate)}.`}
      </p>}
      <div className="mk-fields">
        <Field label="Buscar promoção"><Input value={busca} onChange={(e) => { setBusca(e.target.value); setPagina(1); }} /></Field>
        <Field label="Situação"><Select value={situacao} placeholder="Todas" options={Object.entries(situacoes).map(([value, label]) => ({ value, label }))}
          onChange={(e) => { setSituacao(e.target.value as typeof situacao); setSomenteFila(false); setPagina(1); }} /></Field>
        <Field label="Período"><Select value={periodo} options={[{ value: "30", label: "30 dias" }, { value: "90", label: "90 dias" }, { value: "", label: "Todo o período" }]}
          onChange={(e) => { setPeriodo(e.target.value); setPagina(1); }} /></Field>
      </div>
      {estadoDaLista(lista, lista.data?.total === 0) === "erro" && <ErroCarregar q={lista} oque="as campanhas" />}
      <AvisoAtualizar q={lista} />
      {lista.isLoading && <Spinner label="Carregando campanhas…" />}
      {lista.data?.total === 0 && <Empty title="Nenhuma promoção encontrada." />}
      <ul className="mk-campaign-list">
        {lista.data?.items?.map((c) => <LinhaCampanha key={c.id} c={c} editar={() => setEdicao(c)} abrir={() => setRelatorio(c)} />)}
      </ul>
      {(lista.data?.total ?? 0) > POR_PAGINA && <div className="mk-actions">
        <BotoesPagina pagina={pagina} total={lista.data?.total} tamanho={POR_PAGINA} paginar={setPagina} />
      </div>}
    </section>
    <Publico />
  </>;
}

function percentual(n: number, total: number) {
  return total ? porcentagem(n / total) : "—";
}

function dataLocal(data: string) {
  return fmtDataHoraCurta(data, FUSO_BRASILIA);
}

function LinhaCampanha({ c, editar, abrir }: { c: Campanha; editar: () => void; abrir: () => void }) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node: confirmNode } = useConfirm();
  const params = { path: { id: c.id } };
  const controles = ({
    agendada: ["pausar", "cancelar"], enviando: ["pausar", "cancelar"], pausada: ["retomar", "cancelar"],
  } as const)[c.situacao as "agendada" | "enviando" | "pausada"] ?? [];
  const acao = useMutation({
    mutationFn: async (acao: "excluir" | "duplicar" | "nao-abriu" | "pausar" | "retomar" | "cancelar") => {
      if (acao === "excluir") {
        await api.call(api.client.DELETE("/marketing/campanhas/{id}", { params }));
      } else if (acao === "duplicar" || acao === "nao-abriu") {
        await api.call(api.client.POST("/marketing/campanhas/{id}/duplicar", { params, body: { so_quem_nao_abriu: acao === "nao-abriu" } }));
      } else {
        await api.call(api.client.POST(`/marketing/campanhas/{id}/${acao}`, { params }));
      }
    },
    onSuccess: () => { void qc.invalidateQueries({ queryKey: ["mk-campanhas"] }); },
    onError: (e) => toast(e.message, "erro"),
  });
  return <li className="mk-campaign-row">
    <div><strong>{c.nome}</strong>{c.assunto && <div>{c.assunto}</div>}
      <small>{c.condicoes.length ? `${c.condicoes.length} condições` : "Todos com consentimento"}{c.totais?.publico ? ` · ${c.totais.publico} destinatários` : ""}</small>
    </div>
    <div><span className="mk-situacao">{situacoes[c.situacao as keyof typeof situacoes]}</span>
      <div><small>{dataLocal(c.concluida_em || c.iniciada_em || c.agendada_para || c.criado_em)}</small></div>
    </div>
    <div className="mk-actions">
      {can("marketing.promocoes.editar") && (c.situacao === "rascunho" || c.situacao === "agendada") &&
        <button className="btn" onClick={editar}>Editar</button>}
      {c.situacao !== "rascunho" && <button className="btn" onClick={abrir}>Relatório</button>}
      {can("marketing.promocoes.enviar") && controles.map((v) => <button key={v} className="btn" disabled={acao.isPending}
        onClick={async () => {
          if (v !== "cancelar" || await confirm("Cancelar o envio?", "O envio da promoção é interrompido e não pode ser retomado.", "Cancelar envio", true)) acao.mutate(v);
        }}>
        {{ pausar: "Pausar", retomar: "Retomar", cancelar: "Cancelar envio" }[v]}</button>)}
      {can("marketing.promocoes.editar") && <>
        <button className="btn" disabled={acao.isPending} onClick={() => acao.mutate("duplicar")}>Duplicar</button>
        {c.iniciada_em && <button className="btn" disabled={acao.isPending} onClick={() => acao.mutate("nao-abriu")}>Duplicar para quem não abriu</button>}
        {c.situacao === "rascunho" && <button className="btn" disabled={acao.isPending}
          onClick={async () => { if (await confirm("Excluir o rascunho?", "O rascunho será excluído e não poderá ser recuperado.", "Excluir", true)) acao.mutate("excluir"); }}>Excluir</button>}
      </>}
    </div>
    {!!c.totais?.publico && <dl className="mk-campaign-totais">
      <div><dt>Enviados</dt><dd>{c.totais.enviados}</dd></div>
      <div><dt>Entregues</dt><dd>{c.totais.entregues}</dd></div>
      <div><dt>Abertos</dt><dd>{percentual(c.totais.abertos, c.totais.entregues)}</dd></div>
      <div><dt>Cliques</dt><dd>{percentual(c.totais.cliques, c.totais.entregues)}</dd></div>
      <div><dt>Descadastros</dt><dd>{c.totais.descadastros}</dd></div>
    </dl>}
    {c.pausa_motivo && <p>{c.pausa_motivo}</p>}
    {confirmNode}
  </li>;
}

function Editor({ Publico, inicial, fechar }: { Publico: PublicoEditor; inicial: Rascunho & { id?: string }; fechar: () => void }) {
  const [dados, setDados] = useState(inicial);
  const [passo, setPasso] = useState(0);
  const [quando, setQuando] = useState(() => {
    const data = (inicial as Partial<Campanha>).agendada_para;
    return data ? paraInputDataHora(data, FUSO_BRASILIA) : "";
  });
  const [modo, setModo] = useState(inicial.id && "agendada_para" in inicial && inicial.agendada_para ? "agendar" : "agora");
  const [emails, setEmails] = useState("");
  const [prioritaria, setPrioritaria] = useState(false);
  const [erro, setErro] = useState("");
  const toast = useToast();
  const qc = useQueryClient();
  const can = useCan();
  const lojas = useLojas();
  const [selecionado, setSelecionado] = useState(0);
  const [previewMovel, setPreviewMovel] = useState(false);
  const aplicar = (alteracao: Partial<Rascunho>) => setDados((d) => ({ ...d, ...alteracao }));
  const atualizarPublico = useCallback((publico: Publico) => setDados((d) => ({ ...d, ...publico })), []);
  const previsao = useQuery({
    queryKey: ["mk-previsao", dados.id, dados.versao, modo, quando, prioritaria], enabled: !!dados.id && passo === 2,
    queryFn: () => api.call(api.client.GET("/marketing/campanhas/{id}/previsao", { params: {
      path: { id: dados.id! }, query: { agendada_para: modo === "agendar" && quando ? deInputDataHora(quando) : undefined, prioritaria },
    } })),
  });
  async function gravar(novo: Rascunho = dados) {
    const body: Rascunho = {
      nome: novo.nome, assunto: novo.assunto, pre_cabecalho: novo.pre_cabecalho, remetente_nome: novo.remetente_nome,
      responder_para: novo.responder_para, loja_id: novo.loja_id, condicoes: novo.condicoes, combinar: novo.combinar, blocos: novo.blocos, versao: novo.versao,
    };
    const c = dados.id
      ? await api.call(api.client.PUT("/marketing/campanhas/{id}", { params: { path: { id: dados.id } }, body }))
      : await api.call(api.client.POST(base, { body }));
    setDados(c);
    void qc.invalidateQueries({ queryKey: ["mk-campanhas"] });
    return c;
  }
  const acao = useMutation({
    mutationFn: async (a: { ir?: number; publico?: Publico; enviar?: boolean; teste?: boolean; fechar?: boolean }) => {
      setErro("");
      const c = await gravar({ ...dados, ...a.publico });
      if (a.enviar) {
        const agendada_para = modo === "agendar" ? deInputDataHora(quando) : undefined;
        await api.call(api.client.POST("/marketing/campanhas/{id}/enviar", {
          params: { path: { id: c.id } }, body: { agendada_para, versao: c.versao!, prioritaria },
        }));
        toast("Promoção colocada na fila.", "ok");
      }
      if (a.teste) {
        await api.call(api.client.POST("/marketing/campanhas/{id}/teste", {
          params: { path: { id: c.id } }, body: { emails: emails.split(/[\s,;]+/).filter(Boolean) },
        }));
        toast("E-mail de teste enviado.", "ok");
      }
      if (a.ir !== undefined) setPasso(a.ir);
      if (a.fechar || a.enviar) { void qc.invalidateQueries({ queryKey: ["mk-campanhas"] }); fechar(); }
    },
    onError: (e) => setErro(e.message),
  });
  const blocos = dados.blocos ?? [];
  function mover(origem: number, destino: number) {
    const novos = [...blocos];
    const [b] = novos.splice(origem, 1);
    novos.splice(destino, 0, b);
    aplicar({ blocos: novos });
    setSelecionado(destino);
  }
  const bloco = blocos[selecionado];
  return <div className="mk-editor">
    <header className="mk-cabecalho"><button className="btn" onClick={fechar}>Voltar às promoções</button><h1>{dados.nome || "Nova promoção"}</h1></header>
    <ol className="mk-passos">{etapas.map((nome, i) => <li key={nome} aria-current={i === passo ? "step" : undefined}>{i + 1}. {nome}</li>)}</ol>
    <p className="mk-passo-atual">Passo {passo + 1} de 4 · {etapas[passo]}</p>
    {erro && <p role="alert">{erro}</p>}
    {passo === 0 && <>
      <div className="mk-panel mk-fields">
        <Field label="Nome da promoção"><Input maxLength={100} value={dados.nome} onChange={(e) => aplicar({ nome: e.target.value })} /></Field>
        <Field label="Loja"><Select value={dados.loja_id ?? ""} placeholder="Loja ativa" options={lojas.data?.map((l) => ({ value: l.id, label: l.nome })) ?? []}
          onChange={(e) => aplicar({ loja_id: e.target.value || undefined })} /><ErroOpcoes q={lojas} oque={OQUE.lojas} /></Field>
      </div>
      <Publico inicial={dados} atualizar={atualizarPublico} selecionar={(publico) => {
        if (!dados.nome.trim()) { setErro("Informe o nome da promoção."); return; }
        acao.mutate({ ir: 1, publico });
      }} />
    </>}
    {passo === 1 && <>
      <section className="mk-panel mk-fields">
        <Field label="Assunto"><Input maxLength={200} value={dados.assunto ?? ""} onChange={(e) => aplicar({ assunto: e.target.value })} /></Field>
        <Field label="Texto de prévia"><Input maxLength={250} value={dados.pre_cabecalho ?? ""} onChange={(e) => aplicar({ pre_cabecalho: e.target.value })} /></Field>
        <Field label="Nome do remetente"><Input maxLength={100} value={dados.remetente_nome ?? ""} onChange={(e) => aplicar({ remetente_nome: e.target.value })} /></Field>
        <Field label="Responder para"><Input kind="email" type="email" value={dados.responder_para ?? ""} onChange={(e) => aplicar({ responder_para: e.target.value })} /></Field>
      </section>
      <section className="mk-conteudo">
        <aside className="mk-panel mk-paleta" aria-label="Adicionar bloco">{tipos.map(({ value, label }) => <button className="btn" key={value}
          disabled={blocos.length >= 40} onClick={() => { setSelecionado(blocos.length); aplicar({ blocos: [...blocos, { tipo: value }] }); }}>Adicionar {label.toLowerCase()}</button>)}</aside>
        <div>
          <div className="mk-actions">
            <button className="btn" aria-pressed={!previewMovel} onClick={() => setPreviewMovel(false)}>Computador</button>
            <button className="btn" aria-pressed={previewMovel} onClick={() => setPreviewMovel(true)}>Celular</button>
          </div>
          <Previa dados={dados} movel={previewMovel} selecionado={selecionado} selecionar={setSelecionado} />
        </div>
        {bloco && <section className="mk-panel mk-propriedades">
          <h2>{tipos.find((t) => t.value === bloco.tipo)?.label}</h2>
          <EditarBloco key={selecionado} bloco={bloco} mudar={(b) => aplicar({ blocos: blocos.map((x, i) => i === selecionado ? b : x) })} />
          <div className="mk-actions">
            <button className="btn" disabled={selecionado === 0} onClick={() => mover(selecionado, selecionado - 1)}>Subir</button>
            <button className="btn" disabled={selecionado === blocos.length - 1} onClick={() => mover(selecionado, selecionado + 1)}>Descer</button>
            <button className="btn" onClick={() => { aplicar({ blocos: blocos.filter((_, i) => i !== selecionado) }); setSelecionado(Math.max(0, selecionado - 1)); }}>Remover bloco</button>
          </div>
        </section>}
      </section>
    </>}
    {passo === 2 && <>
      <section className="mk-panel">
        <h2>Data de envio</h2>
        <div className="mk-fields">
          <Field label="Envio"><Select aria-label="Envio" value={modo} onChange={(e) => setModo(e.target.value)} options={[{ value: "agora", label: "Enviar agora" }, { value: "agendar", label: "Agendar" }]} /></Field>
          {modo === "agendar" && <Field label="Data e hora (Bahia)"><Input aria-label="Data e hora (Bahia)" type="datetime-local" value={quando} onChange={(e) => setQuando(e.target.value)} /></Field>}
        </div>
        {can("marketing.promocoes.enviar") && <label className="mk-check"><input type="checkbox" checked={prioritaria}
          onChange={(e) => setPrioritaria(e.target.checked)} /> Priorizar sobre as agendadas desta empresa</label>}
        <p>Os envios são realizados entre 08:00 e 20:00, no horário da Bahia.</p>
      </section>
      <section className="mk-panel"><h2>Previsão de envio</h2>
        {estadoDaLista(previsao, false) === "erro" && <ErroCarregar q={previsao} oque="a previsão de envio" />}
        <AvisoAtualizar q={previsao} />
        <div className="mk-previsao">{previsao.data?.map((d) => <div key={d.dia}>
          <strong>{dataCurta(d.dia)}</strong><span>{d.envios} seus</span><span>{d.outras_campanhas} de outras</span>
        </div>)}</div>
      </section>
    </>}
    {passo === 3 && <div className="mk-publico-grid">
      <div><div className="mk-actions">
        <button className="btn" aria-pressed={!previewMovel} onClick={() => setPreviewMovel(false)}>Computador</button>
        <button className="btn" aria-pressed={previewMovel} onClick={() => setPreviewMovel(true)}>Celular</button>
      </div><Previa dados={dados} movel={previewMovel} /></div>
      <section className="mk-panel">
        <h2>Conferência</h2>
        <ul>
          <li>{dados.assunto?.trim() ? "Assunto preenchido" : "Assunto pendente"}</li>
          <li>{dados.pre_cabecalho?.trim() ? "Texto de prévia preenchido" : "Texto de prévia em branco"}</li>
          <li>{blocos.length} {blocos.length === 1 ? "bloco de conteúdo" : "blocos de conteúdo"}</li>
          <li>Descadastro no rodapé</li>
        </ul>
        <p>{modo === "agendar" ? `Agendada para ${fmtDataHoraSeg(deInputDataHora(quando), FUSO_BRASILIA)}` : "Enviar na próxima janela disponível"}</p>
        {can("marketing.promocoes.enviar") && <>
          <Field label="Endereços de teste"><Input kind="email" type="text" value={emails} placeholder="Até 5 e-mails separados por vírgula" onChange={(e) => setEmails(e.target.value)} /></Field>
          <button className="btn" disabled={!emails.trim() || acao.isPending} onClick={() => acao.mutate({ teste: true })}>Enviar teste</button>
        </>}
      </section>
    </div>}
    <footer className="mk-actions mk-editor-footer">
      {passo > 0 && <button className="btn" disabled={acao.isPending} onClick={() => setPasso(passo - 1)}>Voltar</button>}
      <button className="btn" disabled={!dados.nome.trim() || acao.isPending} onClick={() => acao.mutate({ fechar: true })}>Salvar rascunho</button>
      {passo === 1 && <button className="btn primary" disabled={acao.isPending} onClick={() => acao.mutate({ ir: 2 })}>Continuar para envio</button>}
      {passo === 2 && <button className="btn primary" disabled={acao.isPending || (modo === "agendar" && !quando)} onClick={() => setPasso(3)}>Revisar promoção</button>}
      {passo === 3 && can("marketing.promocoes.enviar") && <button className="btn primary" disabled={acao.isPending}
        onClick={() => acao.mutate({ enviar: true })}>{modo === "agendar" ? "Agendar promoção" : "Confirmar envio"}</button>}
    </footer>
  </div>;
}

function Previa({ dados, movel, selecionado, selecionar }: {
  dados: Rascunho; movel: boolean; selecionado?: number; selecionar?: (i: number) => void;
}) {
  const ids = [...new Set(dados.blocos.flatMap((b) => b.produtos ?? []))].join(",");
  const itens = useQuery({
    queryKey: ["mk-previa-produtos", dados.loja_id, ids], enabled: !!ids,
    queryFn: () => api.call(api.client.GET("/produtos", { params: { query: { ids, loja_id: dados.loja_id, per_page: 500 } } })),
  });
  const loja = dados.loja_id;
  const logo = useQuery({
    queryKey: ["mk-previa-logo", loja], enabled: !!loja && dados.blocos.some((b) => b.tipo === "logo"),
    queryFn: () => api.call(api.client.GET("/lojas/{id}/logo", { params: { path: { id: loja! } } })),
  });
  return <div className={`mk-previa ${movel ? "mk-previa-movel" : ""}`}>
    <ErroOpcoes q={itens} oque="os produtos da prévia" />
    <ErroOpcoes q={logo} oque="a logomarca da loja" />
    <div className="mk-email-envelope"><strong>{dados.assunto || "Assunto do e-mail"}</strong><div>{dados.pre_cabecalho}</div></div>
    <article className="mk-email">
      {dados.blocos?.map((b, i) => {
        const nome = tipos.find((t) => t.value === b.tipo)?.label ?? b.tipo;
        const texto = b.texto?.replaceAll("{{primeiro_nome}}", "Cliente");
        let conteudo;
        switch (b.tipo) {
          case "divisor": conteudo = <hr />; break;
          case "espaco": conteudo = <span className="mk-email-espaco" />; break;
          case "imagem": conteudo = b.url ? <img src={b.url} alt={b.alt || "Imagem da promoção"} /> : "Imagem"; break;
          case "logo": conteudo = logo.data?.imagem ? <img className="mk-email-logo" src={logo.data.imagem} alt="Logomarca da loja" /> : "Logomarca"; break;
          case "texto": conteudo = <span className="mk-email-texto">{texto ? textoPrevia(texto) : nome}</span>; break;
          case "produtos": conteudo = <span className={`mk-email-produtos ${b.colunas === 2 ? "mk-dois" : ""}`}>
            {(b.produtos ?? []).map((id) => {
              const p = itens.data?.items?.find((x) => x.id === id);
              if (!p || (b.ocultar_sem_estoque && Number(p.estoque) <= 0)) return null;
              const congelado = b.precos_congelados?.[id];
              return <span key={id}>{p.nome}<strong>{moeda(congelado?.por ?? p.valor_venda)}</strong></span>;
            })}
            {!b.produtos?.length && "Produtos"}
          </span>; break;
          default: conteudo = <span className={`mk-email-${b.tipo}`}>{texto || nome}</span>;
        }
        return selecionar
          ? <button type="button" key={i} className="mk-email-bloco" aria-pressed={selecionado === i} onClick={() => selecionar(i)}>{conteudo}</button>
          : <div className="mk-email-bloco" key={i}>{conteudo}</div>;
      })}
      <footer>Você recebe esta promoção porque autorizou o envio.<br />Não quero mais receber · Ver no navegador</footer>
    </article>
  </div>;
}

function moeda(valor: string) {
  return brl(Number(valor));
}

function textoPrevia(texto: string) {
  return texto.split(/(\*\*[^*\n]+\*\*|\*[^*\n]+\*|\[[^\]\n]+\]\(https?:\/\/[^ )\n]+\))/g).map((parte, i) => {
    if (parte.startsWith("**") && parte.endsWith("**")) return <strong key={i}>{parte.slice(2, -2)}</strong>;
    if (parte.startsWith("*") && parte.endsWith("*")) return <em key={i}>{parte.slice(1, -1)}</em>;
    const link = parte.match(/^\[([^\]]+)\]\(https?:\/\//);
    if (link) return <u key={i}>{link[1]}</u>;
    return parte;
  });
}

function EditarBloco({ bloco, mudar }: { bloco: Bloco; mudar: (b: Bloco) => void }) {
  const [busca, setBusca] = useState("");
  const produtos = useQuery({
    queryKey: ["mk-bloco-produtos", busca], enabled: bloco.tipo === "produtos",
    queryFn: () => api.call(api.client.GET("/produtos", { params: { query: { q: busca, per_page: 30 } } })),
  });
  const imagem = useMutation({
    mutationFn: async (arquivo: File) => {
      const body = await api.upload<Schemas["ImagemCampanhaMarketing"]>("/marketing/campanhas/imagens", arquivo, arquivo.name);
      return body.url;
    },
    onSuccess: (url) => mudar({ ...bloco, url }),
  });
  const campo = (chave: "texto" | "url" | "alt", label: string) => <Field label={label}>
    <Input value={bloco[chave] ?? ""} onChange={(e) => mudar({ ...bloco, [chave]: e.target.value })} />
  </Field>;
  if (bloco.tipo === "texto") return <TextoBloco texto={bloco.texto ?? ""} mudar={(texto) => mudar({ ...bloco, texto })} />;
  if (bloco.tipo === "titulo") return campo("texto", "Título");
  if (bloco.tipo === "botao") return <>{campo("texto", "Texto do botão")}{campo("url", "URL (vazia usa o WhatsApp da loja)")}</>;
  if (bloco.tipo === "logo") return <p>Usa a logomarca cadastrada na loja.</p>;
  if (bloco.tipo === "imagem") return <>
    <Field label="Imagem (PNG ou JPEG, até 1 MB)"><input type="file" accept="image/png,image/jpeg" disabled={imagem.isPending}
      onChange={(e) => { const arquivo = e.target.files?.[0]; if (arquivo) imagem.mutate(arquivo); }} /></Field>
    {imagem.isError && <p role="alert">{imagem.error.message}</p>}
    {campo("alt", "Texto alternativo")}
  </>;
  if (bloco.tipo !== "produtos") return null;
  const ids = bloco.produtos ?? [];
  return <>
    <Field label="Buscar produto"><Input value={busca} onChange={(e) => setBusca(e.target.value)} /></Field>
    <Field label="Adicionar produto"><Select value="" placeholder="Selecione" options={(produtos.data?.items ?? [])
      .filter((p) => !ids.includes(p.id)).map((p) => ({ value: p.id, label: p.nome }))}
      onChange={(e) => { if (e.target.value) mudar({ ...bloco, produtos: [...ids, e.target.value] }); }} /></Field>
    <ErroOpcoes q={produtos} oque="os produtos" />
    <ul className="mk-list">{ids.map((id, i) => <li key={id}>
      {produtos.data?.items?.find((p) => p.id === id)?.nome ?? `Produto ${i + 1}`}
      <button className="btn" onClick={() => mudar({ ...bloco, produtos: ids.filter((x) => x !== id) })}>Remover</button>
    </li>)}</ul>
    <Field label="Colunas"><Select value={String(bloco.colunas ?? 1)} options={[{ value: "1", label: "1 coluna" }, { value: "2", label: "2 colunas" }]}
      onChange={(e) => mudar({ ...bloco, colunas: Number(e.target.value) })} /></Field>
    <label className="mk-check"><input type="checkbox" checked={bloco.exibir_de_por ?? false}
      onChange={(e) => mudar({ ...bloco, exibir_de_por: e.target.checked })} /> Mostrar preço de/por</label>
    <label className="mk-check"><input type="checkbox" checked={bloco.congelar_preco ?? false}
      onChange={(e) => mudar({ ...bloco, congelar_preco: e.target.checked })} /> Fixar o preço atual</label>
    <label className="mk-check"><input type="checkbox" checked={bloco.ocultar_sem_estoque ?? false}
      onChange={(e) => mudar({ ...bloco, ocultar_sem_estoque: e.target.checked })} /> Ocultar sem estoque</label>
  </>;
}

function TextoBloco({ texto, mudar }: { texto: string; mudar: (texto: string) => void }) {
  const campo = useRef<HTMLTextAreaElement>(null);
  function inserir(inicio: string, fim = "", sugestao = "") {
    const el = campo.current;
    if (!el) return;
    const { selectionStart: de, selectionEnd: ate } = el;
    mudar(texto.slice(0, de) + inicio + (texto.slice(de, ate) || sugestao) + fim + texto.slice(ate));
    el.focus();
  }
  return <div>
    <div className="mk-actions">
      <button type="button" className="btn" onClick={() => inserir("**", "**", "Texto")}>Negrito</button>
      <button type="button" className="btn" onClick={() => inserir("*", "*", "Texto")}>Itálico</button>
      <button type="button" className="btn" onClick={() => inserir("[", "](https://)", "Link")}>Link</button>
      <button type="button" className="btn" onClick={() => inserir("{{primeiro_nome}}")}>Primeiro nome</button>
    </div>
    <Field label="Texto"><textarea ref={campo} rows={5} value={texto} onChange={(e) => mudar(e.target.value)} /></Field>
  </div>;
}

function Relatorio({ campanha, fechar }: { campanha: Campanha; fechar: () => void }) {
  const podeLink = useCan()("marketing.promocoes.enviar"); // LINK-01
  const [pagina, setPagina] = useState(1);
  const [busca, setBusca] = useState("");
  type Filtro = "fila" | "enviado" | "entregue" | "devolvido" | "recusado" | "erro" | "aberto" | "clicado" | "descadastrado" | "spam";
  const [filtro, setFiltro] = useState<Filtro | "">("");
  const q = useQuery({
    queryKey: ["mk-relatorio", campanha.id, pagina, busca, filtro], refetchInterval: 3000,
    queryFn: () => api.call(api.client.GET("/marketing/campanhas/{id}/relatorio", { params: {
      path: { id: campanha.id }, query: { page: pagina, per_page: POR_PAGINA_DEST, q: busca, situacao: filtro || undefined },
    } })),
  });
  const r = q.data;
  return <section className="mk-relatorio">
    <header className="mk-cabecalho"><button className="btn" onClick={fechar}>Voltar às promoções</button><h1>Relatório da promoção</h1></header>
    <h2>{campanha.nome}</h2>
    <LinkPublico tipo="campanha" id={campanha.id} pode={podeLink} />
    {estadoDaLista(q, false) === "erro" && <ErroCarregar q={q} oque="o relatório da promoção" />}
    <AvisoAtualizar q={q} />
    {r && <>
      <dl className="mk-metricas">
        {([["Enviados", r.enviados], ["Entregues", r.entregues], ["Abertos", r.abertos], ["Clicados", r.clicados],
          ["Devolvidos", r.devolvidos], ["Descadastros", r.descadastrados], ["Spam", r.spam]] as const).map(([label, valor]) =>
          <div key={label}><dt>{label}</dt><dd>{valor}</dd></div>)}
      </dl>
      <div className="mk-publico-grid">
        <section className="mk-panel"><h3>Funil de entrega</h3>
          <dl className="mk-contagem">
            {([["Atendem às condições", r.funil.atendem], ["E-mail válido", r.funil.com_email], ["Com consentimento", r.funil.com_consentimento],
              ["Fora da lista de bloqueio", r.funil.fora_do_bloqueio]] as const).map(([label, valor]) =>
              <div key={label}><dt>{label}</dt><dd>{valor}</dd></div>)}
          </dl>
        </section>
        <section className="mk-panel"><h3>Aberturas por dia</h3><p>Aberturas são estimadas. Aplicativos de e-mail podem abrir mensagens automaticamente.</p>
          {r.aberturas?.map((d) => <p key={d.dia}>{d.dia} · {d.total}</p>)}
          <h3>Cliques por link</h3><ul className="mk-list">{r.links?.map((l) => <li key={l.url}>{l.url} · {l.total}</li>)}</ul>
        </section>
      </div>
      <section className="mk-panel"><h3>Vendas depois do clique</h3>
        <p>{r.vendas} vendas · {brl(Number(r.valor_vendas))} · Até 7 dias após o clique</p>
      </section>
      <section className="mk-panel"><h3>Destinatários</h3>
        <div className="mk-fields">
          <Field label="Buscar destinatário"><Input value={busca} onChange={(e) => { setBusca(e.target.value); setPagina(1); }} /></Field>
          <Field label="Evento ou situação"><Select value={filtro} placeholder="Todos" options={Object.entries({
            fila: "Na fila", enviado: "Enviado", entregue: "Entregue", devolvido: "Devolvido", recusado: "Recusado", erro: "Erro",
            aberto: "Aberto", clicado: "Clicado", descadastrado: "Descadastrado", spam: "Spam",
          }).map(([value, label]) => ({ value, label }))} onChange={(e) => { setFiltro(e.target.value as Filtro | ""); setPagina(1); }} /></Field>
        </div>
        <ul className="mk-list">{r.destinatarios.items?.map((d) => <li key={d.id}><strong>{d.email}</strong>{d.situacao}</li>)}</ul>
        {r.destinatarios.total > POR_PAGINA_DEST && <div className="mk-actions">
          <BotoesPagina pagina={pagina} total={r.destinatarios.total} tamanho={POR_PAGINA_DEST} paginar={setPagina} />
        </div>}
      </section>
    </>}
  </section>;
}
