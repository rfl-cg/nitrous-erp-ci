import { useRef, type ComponentType } from "react";
import { brl } from "../../lib/format";
import { useCan } from "../../lib/session";
import { Link } from "@tanstack/react-router";
import { Empty, Field, Input, Select, Spinner } from "../../ui/ui";
import { AvisoAtualizar, ErroCarregar, ErroOpcoes, estadoDaLista } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { FUSO_BRASILIA, dataCurta, deInputDataHora, fmtDataHoraSeg } from "../../lib/datas";
import { BotoesPagina } from "../../ui/Paginacao";
import { LinkPublico } from "../../ui/LinkPublico";
import {
  controlesDaCampanha,
  dataLocalCampanha,
  ETAPAS_CAMPANHA,
  EVENTOS_RELATORIO,
  moedaCampanha,
  percentual,
  POR_PAGINA_CAMPANHAS,
  POR_PAGINA_DEST,
  SITUACOES_CAMPANHA,
  TIPOS_BLOCO,
  useCampanhaAcoes,
  useCampanhaEditor,
  useCampanhaRelatorio,
  useCampanhasLista,
  useEditarBloco,
  usePreviaCampanha,
  type BlocoCampanha,
  type CampanhaMarketing,
  type FiltroEventoRelatorio,
  type RascunhoCampanha,
  type SituacaoCampanha,
} from "./campanhas-regras";
import type { CriteriosPublico } from "./publico-regras";

type PublicoEditor = ComponentType<{ inicial?: CriteriosPublico; selecionar?: (p: CriteriosPublico) => void; atualizar?: (p: CriteriosPublico) => void; chave?: string }>;

export function Campanhas({ Publico }: { Publico: PublicoEditor }) {
  const st = useCampanhasLista();
  if (st.edicao) return <Editor Publico={Publico} inicial={st.edicao} abertura={st.aberturaEdicao} fechar={st.fecharEdicao} />;
  if (st.relatorio) return <Relatorio campanha={st.relatorio} abertura={st.aberturaRelatorio} fechar={st.fecharRelatorio} />;
  return <>
    <header className="mk-cabecalho">
      <h1>Promoções por e-mail</h1>
      <div className="mk-actions">
        {st.can("marketing.bloqueios.ver|marketing.bloqueios.editar") && <Link className="btn" to="/marketing/bloqueios">Descadastros</Link>}
        {st.can("marketing.promocoes.editar") && <button className="btn primary" onClick={st.abrirNova}>Nova promoção</button>}
      </div>
    </header>
    {/* ROB-77: sem isto a cota sumia calada quando a leitura falhava; a falha de uma atualização (a cada 5 s) com a cota na tela só avisa */}
    <ErroOpcoes q={st.resumo} oque="a cota de envios" />
    <AvisoAtualizar q={st.resumo} />
    {st.resumo.data && <section className="mk-panel mk-campanhas" aria-label="Cota da plataforma">
      <div className="mk-cabecalho">
        <div><strong>Envios de hoje: {st.resumo.data.envios_hoje} de {st.resumo.data.limite_diario}</strong>
          <div>Brevo · {st.resumo.data.reserva_sistema} reservados para e-mails do sistema · {st.resumo.data.na_fila} na fila da empresa</div>
        </div>
        <button className="btn" aria-pressed={st.somenteFila} onClick={st.alternarFila}>{st.somenteFila ? "Ver todas" : "Ver fila"}</button>
      </div>
      <progress max={st.resumo.data.limite_diario} value={st.resumo.data.envios_hoje} aria-label="Cota diária utilizada" />
      <dl className="mk-metricas">
        <div><dt>Enviados (30 dias)</dt><dd>{st.resumo.data.enviados}</dd></div>
        <div><dt>Entregues</dt><dd>{percentual(st.resumo.data.entregues, st.resumo.data.enviados)}</dd></div>
        <div><dt>Abertos (estimado)</dt><dd>{percentual(st.resumo.data.abertos, st.resumo.data.entregues)}</dd></div>
        <div><dt>Cliques</dt><dd>{percentual(st.resumo.data.cliques, st.resumo.data.entregues)}</dd></div>
        <div><dt>Descadastros</dt><dd>{st.resumo.data.descadastros}</dd></div>
      </dl>
    </section>}
    <section className="mk-panel mk-campanhas">
      <h2>Campanhas</h2>
      {st.resumo.data?.pausa_motivo && <p role="status"><strong>Envios pausados pela plataforma.</strong>{" "}
        {st.resumo.data.pausa_motivo}{st.resumo.data.pausa_ate && ` Nova tentativa a partir de ${fmtDataHoraSeg(st.resumo.data.pausa_ate)}.`}
      </p>}
      <div className="mk-fields">
        <Field label="Buscar promoção"><Input value={st.busca} onChange={(e) => st.mudarBusca(e.target.value)} /></Field>
        <Field label="Situação"><Select value={st.situacao} placeholder="Todas" options={Object.entries(SITUACOES_CAMPANHA).map(([value, label]) => ({ value, label }))}
          onChange={(e) => st.mudarSituacao(e.target.value as SituacaoCampanha | "")} /></Field>
        <Field label="Período"><Select value={st.periodo} options={[{ value: "30", label: "30 dias" }, { value: "90", label: "90 dias" }, { value: "", label: "Todo o período" }]}
          onChange={(e) => st.mudarPeriodo(e.target.value)} /></Field>
      </div>
      {estadoDaLista(st.lista, st.lista.data?.total === 0) === "erro" && <ErroCarregar q={st.lista} oque="as campanhas" />}
      <AvisoAtualizar q={st.lista} />
      {st.lista.isLoading && <Spinner label="Carregando campanhas…" />}
      {st.lista.data?.total === 0 && <Empty title="Nenhuma promoção encontrada." />}
      <ul className="mk-campaign-list">
        {st.lista.data?.items?.map((c) => <LinhaCampanha key={c.id} c={c} editar={() => st.abrirEdicao(c)} abrir={() => st.abrirRelatorio(c)} />)}
      </ul>
      {(st.lista.data?.total ?? 0) > POR_PAGINA_CAMPANHAS && <div className="mk-actions">
        <BotoesPagina pagina={st.pagina} total={st.lista.data?.total} tamanho={POR_PAGINA_CAMPANHAS} paginar={st.setPagina} />
      </div>}
    </section>
    <Publico chave={`mk-publico-lista:${st.aberturaEdicao}:${st.aberturaRelatorio}`} />
  </>;
}

function LinhaCampanha({ c, editar, abrir }: { c: CampanhaMarketing; editar: () => void; abrir: () => void }) {
  const can = useCan();
  const acoes = useCampanhaAcoes({ id: c.id });
  const controles = controlesDaCampanha(c.situacao);
  return <li className="mk-campaign-row">
    <div><strong>{c.nome}</strong>{c.assunto && <div>{c.assunto}</div>}
      <small>{c.condicoes.length ? `${c.condicoes.length} condições` : "Todos com consentimento"}{c.totais?.publico ? ` · ${c.totais.publico} destinatários` : ""}</small>
    </div>
    <div><span className="mk-situacao">{SITUACOES_CAMPANHA[c.situacao as SituacaoCampanha]}</span>
      <div><small>{dataLocalCampanha(c.concluida_em || c.iniciada_em || c.agendada_para || c.criado_em)}</small></div>
    </div>
    <div className="mk-actions">
      {can("marketing.promocoes.editar") && (c.situacao === "rascunho" || c.situacao === "agendada") &&
        <button className="btn" onClick={editar}>Editar</button>}
      {c.situacao !== "rascunho" && <button className="btn" onClick={abrir}>Relatório</button>}
      {can("marketing.promocoes.enviar") && controles.map((v) => <button key={v} className="btn" disabled={acoes.ocupado}
        onClick={() => void acoes.executar(c.id, v)}>
        {{ pausar: "Pausar", retomar: "Retomar", cancelar: "Cancelar envio" }[v]}</button>)}
      {can("marketing.promocoes.editar") && <>
        <button className="btn" disabled={acoes.ocupado} onClick={() => void acoes.executar(c.id, "duplicar")}>Duplicar</button>
        {c.iniciada_em && <button className="btn" disabled={acoes.ocupado} onClick={() => void acoes.executar(c.id, "nao-abriu")}>Duplicar para quem não abriu</button>}
        {c.situacao === "rascunho" && <button className="btn" disabled={acoes.ocupado}
          onClick={() => void acoes.executar(c.id, "excluir")}>Excluir</button>}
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
    {acoes.confirmNode}
  </li>;
}

function Editor({ Publico, inicial, abertura, fechar }: { Publico: PublicoEditor; inicial: RascunhoCampanha & { id?: string }; abertura: number; fechar: () => void }) {
  const ed = useCampanhaEditor({ inicial, abertura, fechar });
  const bloco = ed.blocos[ed.selecionado];
  return <div className="mk-editor">
    <header className="mk-cabecalho"><button className="btn" onClick={() => { ed.abortar(); fechar(); }}>Voltar às promoções</button><h1>{ed.dados.nome || "Nova promoção"}</h1></header>
    <ol className="mk-passos">{ETAPAS_CAMPANHA.map((nome, i) => <li key={nome} aria-current={i === ed.passo ? "step" : undefined}>{i + 1}. {nome}</li>)}</ol>
    <p className="mk-passo-atual">Passo {ed.passo + 1} de 4 · {ETAPAS_CAMPANHA[ed.passo]}</p>
    {ed.erro && <p role="alert">{ed.erro}</p>}
    {ed.passo === 0 && <>
      <div className="mk-panel mk-fields">
        <Field label="Nome da promoção"><Input maxLength={100} value={ed.dados.nome} onChange={(e) => ed.aplicar({ nome: e.target.value })} /></Field>
        <Field label="Loja"><Select value={ed.dados.loja_id ?? ""} placeholder="Loja ativa" options={ed.lojas.data?.map((l) => ({ value: l.id, label: l.nome })) ?? []}
          onChange={(e) => ed.aplicar({ loja_id: e.target.value || undefined })} /><ErroOpcoes q={ed.lojas} oque={OQUE.lojas} /></Field>
      </div>
      <Publico chave={`mk-publico-editor:${abertura}:${ed.visitaPublico}`} inicial={ed.dados} atualizar={ed.atualizarPublico} selecionar={(publico) => {
        if (!ed.dados.nome.trim()) { ed.setErro("Informe o nome da promoção."); return; }
        void ed.executar({ ir: 1, publico });
      }} />
    </>}
    {ed.passo === 1 && <>
      <section className="mk-panel mk-fields">
        <Field label="Assunto"><Input maxLength={200} value={ed.dados.assunto ?? ""} onChange={(e) => ed.aplicar({ assunto: e.target.value })} /></Field>
        <Field label="Texto de prévia"><Input maxLength={250} value={ed.dados.pre_cabecalho ?? ""} onChange={(e) => ed.aplicar({ pre_cabecalho: e.target.value })} /></Field>
        <Field label="Nome do remetente"><Input maxLength={100} value={ed.dados.remetente_nome ?? ""} onChange={(e) => ed.aplicar({ remetente_nome: e.target.value })} /></Field>
        <Field label="Responder para"><Input kind="email" type="email" value={ed.dados.responder_para ?? ""} onChange={(e) => ed.aplicar({ responder_para: e.target.value })} /></Field>
      </section>
      <section className="mk-conteudo">
        <aside className="mk-panel mk-paleta" aria-label="Adicionar bloco">{TIPOS_BLOCO.map(({ value, label }) => <button className="btn" key={value}
          disabled={ed.blocos.length >= 40} onClick={() => ed.adicionarBloco(value)}>Adicionar {label.toLowerCase()}</button>)}</aside>
        <div>
          <div className="mk-actions">
            <button className="btn" aria-pressed={!ed.previewMovel} onClick={() => ed.setPreviewMovel(false)}>Computador</button>
            <button className="btn" aria-pressed={ed.previewMovel} onClick={() => ed.setPreviewMovel(true)}>Celular</button>
          </div>
          <PreviaCampanha dados={ed.dados} movel={ed.previewMovel} selecionado={ed.selecionado} selecionar={ed.setSelecionado} />
        </div>
        {bloco && <section className="mk-panel mk-propriedades">
          <h2>{TIPOS_BLOCO.find((t) => t.value === bloco.tipo)?.label}</h2>
          <EditarBlocoCampanha key={ed.selecionado} bloco={bloco} mudar={(b) => ed.alterarBloco(ed.selecionado, b)} />
          <div className="mk-actions">
            <button className="btn" disabled={ed.selecionado === 0} onClick={() => ed.moverBloco(ed.selecionado, ed.selecionado - 1)}>Subir</button>
            <button className="btn" disabled={ed.selecionado === ed.blocos.length - 1} onClick={() => ed.moverBloco(ed.selecionado, ed.selecionado + 1)}>Descer</button>
            <button className="btn" onClick={() => ed.removerBloco(ed.selecionado)}>Remover bloco</button>
          </div>
        </section>}
      </section>
    </>}
    {ed.passo === 2 && <>
      <section className="mk-panel">
        <h2>Data de envio</h2>
        <div className="mk-fields">
          <Field label="Envio"><Select aria-label="Envio" value={ed.modo} onChange={(e) => ed.setModo(e.target.value as "agora" | "agendar")} options={[{ value: "agora", label: "Enviar agora" }, { value: "agendar", label: "Agendar" }]} /></Field>
          {ed.modo === "agendar" && <Field label="Data e hora (Bahia)"><Input aria-label="Data e hora (Bahia)" type="datetime-local" value={ed.quando} onChange={(e) => ed.setQuando(e.target.value)} /></Field>}
        </div>
        {ed.can("marketing.promocoes.enviar") && <label className="mk-check"><input type="checkbox" checked={ed.prioritaria}
          onChange={(e) => ed.setPrioritaria(e.target.checked)} /> Priorizar sobre as agendadas desta empresa</label>}
        <p>Os envios são realizados entre 08:00 e 20:00, no horário da Bahia.</p>
      </section>
      <section className="mk-panel"><h2>Previsão de envio</h2>
        {estadoDaLista(ed.previsao, false) === "erro" && <ErroCarregar q={ed.previsao} oque="a previsão de envio" />}
        <AvisoAtualizar q={ed.previsao} />
        <div className="mk-previsao">{ed.previsao.data?.map((d) => <div key={d.dia}>
          <strong>{dataCurta(d.dia)}</strong><span>{d.envios} seus</span><span>{d.outras_campanhas} de outras</span>
        </div>)}</div>
      </section>
    </>}
    {ed.passo === 3 && <div className="mk-publico-grid">
      <div><div className="mk-actions">
        <button className="btn" aria-pressed={!ed.previewMovel} onClick={() => ed.setPreviewMovel(false)}>Computador</button>
        <button className="btn" aria-pressed={ed.previewMovel} onClick={() => ed.setPreviewMovel(true)}>Celular</button>
      </div><PreviaCampanha dados={ed.dados} movel={ed.previewMovel} /></div>
      <section className="mk-panel">
        <h2>Conferência</h2>
        <ul>
          <li>{ed.dados.assunto?.trim() ? "Assunto preenchido" : "Assunto pendente"}</li>
          <li>{ed.dados.pre_cabecalho?.trim() ? "Texto de prévia preenchido" : "Texto de prévia em branco"}</li>
          <li>{ed.blocos.length} {ed.blocos.length === 1 ? "bloco de conteúdo" : "blocos de conteúdo"}</li>
          <li>Descadastro no rodapé</li>
        </ul>
        <p>{ed.modo === "agendar" ? `Agendada para ${fmtDataHoraSeg(deInputDataHora(ed.quando), FUSO_BRASILIA)}` : "Enviar na próxima janela disponível"}</p>
        {ed.can("marketing.promocoes.enviar") && <>
          <Field label="Endereços de teste"><Input kind="email" type="text" value={ed.emails} placeholder="Até 5 e-mails separados por vírgula" onChange={(e) => ed.setEmails(e.target.value)} /></Field>
          <button className="btn" disabled={!ed.emails.trim() || ed.ocupado} onClick={() => void ed.executar({ teste: true })}>Enviar teste</button>
        </>}
      </section>
    </div>}
    <footer className="mk-actions mk-editor-footer">
      {ed.passo > 0 && <button className="btn" disabled={ed.ocupado} onClick={() => ed.setPasso(ed.passo - 1)}>Voltar</button>}
      <button className="btn" disabled={!ed.dados.nome.trim() || ed.ocupado} onClick={() => void ed.executar({ fechar: true })}>Salvar rascunho</button>
      {ed.passo === 1 && <button className="btn primary" disabled={ed.ocupado} onClick={() => void ed.executar({ ir: 2 })}>Continuar para envio</button>}
      {ed.passo === 2 && <button className="btn primary" disabled={ed.ocupado || (ed.modo === "agendar" && !ed.quando)} onClick={() => ed.setPasso(3)}>Revisar promoção</button>}
      {ed.passo === 3 && ed.can("marketing.promocoes.enviar") && <button className="btn primary" disabled={ed.ocupado}
        onClick={() => void ed.executar({ enviar: true })}>{ed.modo === "agendar" ? "Agendar promoção" : "Confirmar envio"}</button>}
    </footer>
    {ed.confirmNode}
  </div>;
}

export function PreviaCampanha({ dados, movel, selecionado, selecionar }: {
  dados: RascunhoCampanha; movel: boolean; selecionado?: number; selecionar?: (i: number) => void;
}) {
  const { itens, logo } = usePreviaCampanha(dados);
  return <div className={`mk-previa ${movel ? "mk-previa-movel" : ""}`}>
    <ErroOpcoes q={itens} oque="os produtos da prévia" />
    <ErroOpcoes q={logo} oque="a logomarca da loja" />
    <div className="mk-email-envelope"><strong>{dados.assunto || "Assunto do e-mail"}</strong><div>{dados.pre_cabecalho}</div></div>
    <article className="mk-email">
      {dados.blocos?.map((b, i) => {
        const nome = TIPOS_BLOCO.find((t) => t.value === b.tipo)?.label ?? b.tipo;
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
              return <span key={id}>{p.nome}<strong>{moedaCampanha(congelado?.por ?? p.valor_venda)}</strong></span>;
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

function textoPrevia(texto: string) {
  return texto.split(/(\*\*[^*\n]+\*\*|\*[^*\n]+\*|\[[^\]\n]+\]\(https?:\/\/[^ )\n]+\))/g).map((parte, i) => {
    if (parte.startsWith("**") && parte.endsWith("**")) return <strong key={i}>{parte.slice(2, -2)}</strong>;
    if (parte.startsWith("*") && parte.endsWith("*")) return <em key={i}>{parte.slice(1, -1)}</em>;
    const link = parte.match(/^\[([^\]]+)\]\(https?:\/\//);
    if (link) return <u key={i}>{link[1]}</u>;
    return parte;
  });
}

export function EditarBlocoCampanha({ bloco, mudar }: { bloco: BlocoCampanha; mudar: (b: BlocoCampanha) => void }) {
  const { busca, setBusca, produtos, imagem } = useEditarBloco(bloco, mudar);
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
      <button type="button" className="btn" onClick={() => mudar({ ...bloco, produtos: ids.filter((x) => x !== id) })}>Remover</button>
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

function Relatorio({ campanha, abertura, fechar }: { campanha: CampanhaMarketing; abertura: number; fechar: () => void }) {
  const r = useCampanhaRelatorio(campanha.id, abertura);
  const dados = r.q.data;
  return <section className="mk-relatorio">
    <header className="mk-cabecalho"><button className="btn" onClick={fechar}>Voltar às promoções</button><h1>Relatório da promoção</h1></header>
    <h2>{campanha.nome}</h2>
    <LinkPublico tipo="campanha" id={campanha.id} pode={r.podeLink} />
    {estadoDaLista(r.q, false) === "erro" && <ErroCarregar q={r.q} oque="o relatório da promoção" />}
    <AvisoAtualizar q={r.q} />
    {dados && <>
      <dl className="mk-metricas">
        {([["Enviados", dados.enviados], ["Entregues", dados.entregues], ["Abertos", dados.abertos], ["Clicados", dados.clicados],
          ["Devolvidos", dados.devolvidos], ["Descadastros", dados.descadastrados], ["Spam", dados.spam]] as const).map(([label, valor]) =>
          <div key={label}><dt>{label}</dt><dd>{valor}</dd></div>)}
      </dl>
      <div className="mk-publico-grid">
        <section className="mk-panel"><h3>Funil de entrega</h3>
          <dl className="mk-contagem">
            {([["Atendem às condições", dados.funil.atendem], ["E-mail válido", dados.funil.com_email], ["Com consentimento", dados.funil.com_consentimento],
              ["Fora da lista de bloqueio", dados.funil.fora_do_bloqueio]] as const).map(([label, valor]) =>
              <div key={label}><dt>{label}</dt><dd>{valor}</dd></div>)}
          </dl>
        </section>
        <section className="mk-panel"><h3>Aberturas por dia</h3><p>Aberturas são estimadas. Aplicativos de e-mail podem abrir mensagens automaticamente.</p>
          {dados.aberturas?.map((d) => <p key={d.dia}>{d.dia} · {d.total}</p>)}
          <h3>Cliques por link</h3><ul className="mk-list">{dados.links?.map((l) => <li key={l.url}>{l.url} · {l.total}</li>)}</ul>
        </section>
      </div>
      <section className="mk-panel"><h3>Vendas depois do clique</h3>
        <p>{dados.vendas} vendas · {brl(Number(dados.valor_vendas))} · Até 7 dias após o clique</p>
      </section>
      <section className="mk-panel"><h3>Destinatários</h3>
        <div className="mk-fields">
          <Field label="Buscar destinatário"><Input value={r.busca} onChange={(e) => r.mudarBusca(e.target.value)} /></Field>
          <Field label="Evento ou situação"><Select value={r.filtro} placeholder="Todos" options={Object.entries(EVENTOS_RELATORIO).map(([value, label]) => ({ value, label }))}
            onChange={(e) => r.mudarFiltro(e.target.value as FiltroEventoRelatorio | "")} /></Field>
        </div>
        <ul className="mk-list">{dados.destinatarios.items?.map((d) => <li key={d.id}><strong>{d.email}</strong>{d.situacao}</li>)}</ul>
        {dados.destinatarios.total > POR_PAGINA_DEST && <div className="mk-actions">
          <BotoesPagina pagina={r.pagina} total={dados.destinatarios.total} tamanho={POR_PAGINA_DEST} paginar={r.setPagina} />
        </div>}
      </section>
    </>}
  </section>;
}
