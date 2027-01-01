import "./precos.css";
import { msgFixa } from "../../lib/erro";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { Camera, ChatText, FilePdf, Image as ImageIcon, MagnifyingGlass, PencilSimple, Plus, Sparkle, Warning, X, Info, CheckCircle } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { abrirBlobEmAba } from "../../lib/format";
import { useUrlLocal } from "../../lib/imagem";
import { api, useCan } from "../../lib/session";
import { Button, Field, Input, Select, Sheet, Spinner, useConfirm, useToast } from "../../ui/ui";
import { ErroCarregar, ErroOpcoes, estadoDaLista, opcoesFalharam } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { pegarCompartilhados } from "./compartilhado";
import { brlCentavos, centavosDe, hojeISO, reduzirImagem, textoCentavos, usd } from "./util";
import { paraCentavos } from "../../lib/numeros";
import { digits } from "../../lib/format";
import { dataCurta } from "../../lib/datas";
import { useDebouncedValor } from "../../lib/debounce";
import { FotoProduto } from "../../ui/FotoProduto";

type Envio = Schemas["MonitorEnvio"];
type Tipo = "foto" | "pdf" | "print" | "texto";
type LinhaEd = { chave: number; gravar: boolean; nome: string; lido: string; preco: string; qtd: number; unidade: string; itemId?: string; itemNome?: string; fotoId?: string; ligacao?: string };

const FONTES: { tipo: Tipo; rotulo: string; icone: typeof Camera }[] = [
  { tipo: "foto", rotulo: "Foto", icone: Camera },
  { tipo: "pdf", rotulo: "PDF", icone: FilePdf },
  { tipo: "print", rotulo: "Print", icone: ImageIcon },
  { tipo: "texto", rotulo: "Texto", icone: ChatText },
];
const MAX_PAGINAS = 8;

let seq = 0;
const novaLinha = (p: Partial<LinhaEd> = {}): LinhaEd => ({ chave: ++seq, gravar: true, nome: "", lido: "", preco: "", qtd: 1, unidade: "un", ...p });

/** Miniatura de uma página enviada (foto ou print); o PDF mostra só o nome. */
function Miniatura({ arq }: { arq: File }) {
  const url = useUrlLocal(arq.type.startsWith("image/") ? arq : null);
  return url ? <img src={url} alt={arq.name} /> : <span>{arq.name}</span>;
}

/** O gasto de IA de hoje e o teto diário: a caixa, o envio e o modal do teto leem a mesma consulta. */
export const useGastoIA = (enabled = true) => useQuery({ queryKey: ["precos-gasto"], queryFn: () => api.call(api.client.GET("/precos-concorrentes/gasto")), enabled });

/** Quanto a IA gastou hoje contra o teto diário (mostrado em todo envio). */
export function CaixaGasto({ ocultarDica = false }: { ocultarDica?: boolean }) {
  const gasto = useGastoIA();
  const data = gasto.data;
  // sem isto a falha só sumia com a caixa (TD-ERRO-LISTAS-e)
  if (!data) return <ErroOpcoes q={gasto} oque={OQUE.gastoIA} />;
  const cheio = data.teto_atingido;
  const frac = data.teto_diario_microusd > 0 ? Math.min(1, data.hoje_microusd / data.teto_diario_microusd) : 1;
  return (
    <div className="pc-gasto" data-testid="precos-gasto">
      <div className="l"><span><Sparkle className="ic" size={14} /> IA hoje</span><b className="num">{usd(data.hoje_microusd)} de {usd(data.teto_diario_microusd)}</b></div>
      <div className={`pc-track ${cheio ? "cheio" : ""}`}><i style={{ transform: `scaleX(${frac})` }} /></div>
      {!cheio && !ocultarDica && data.leitura_ia && <span>Cada encarte custa alguns centavos de dólar; total no mês: {usd(data.mes_microusd)}.</span>}
    </div>
  );
}

/**
 * Enviar um encarte (LX-09): concorrente, páginas ou texto, validade, leitura pela IA e a CONFERÊNCIA antes de gravar. Serve ao
 * Modo vendedor (celular) e ao computador (dentro de uma janela): só muda a moldura em volta.
 */
export function EnviarEncarte({ onConcluido }: { onConcluido?: () => void }) {
  const qc = useQueryClient();
  const toast = useToast();
  const can = useCan();
  const { confirm, node: confirmacao } = useConfirm();
  const empresas = useQuery({ queryKey: ["precos-empresas"], queryFn: () => api.call(api.client.GET("/precos-concorrentes/empresas")) });
  // erro-silencioso: a falha do gasto já aparece na caixa do gasto (<CaixaGasto />, a mesma consulta, com «Tentar de novo»); aqui só o teto e a IA ligada
  const gasto = useGastoIA();
  const [empresaId, setEmpresaId] = useState("");
  const [novaEmpresa, setNovaEmpresa] = useState<string | null>(null);
  const [tipo, setTipo] = useState<Tipo>("foto");
  const [arquivos, setArquivos] = useState<File[]>([]);
  const [texto, setTexto] = useState("");
  const [de, setDe] = useState(hojeISO());
  const [ate, setAte] = useState("");
  const [lendo, setLendo] = useState(false);
  const [erro, setErro] = useState<{ codigo: string; msg: string } | null>(null);
  const [envio, setEnvio] = useState<Envio | null>(null);
  const [linhas, setLinhas] = useState<LinhaEd[]>([]);
  const [gravando, setGravando] = useState(false);
  const [trocando, setTrocando] = useState<number | null>(null);
  const aberto = useRef<{ id: string; enviadas: number } | null>(null);
  const entrada = useRef<HTMLInputElement>(null);

  const ativas = (empresas.data ?? []).filter((e) => e.ativo);
  useEffect(() => {
    if (!empresaId && ativas.length) setEmpresaId(ativas[0].id);
  }, [ativas, empresaId]);
  // qualquer mudança nos dados do envio recomeça um envio novo (o rascunho antigo some da lista sozinho)
  useEffect(() => { aberto.current = null; }, [empresaId, tipo, arquivos, texto, de, ate]);
  // veio do «Compartilhar» do celular: já traz as páginas ou o texto
  useEffect(() => {
    if (new URLSearchParams(window.location.search).get("compartilhado") === null) return;
    void pegarCompartilhados().then((c) => {
      if (c.arquivos.length) {
        setArquivos(c.arquivos.slice(0, MAX_PAGINAS));
        setTipo(c.arquivos.every((a) => a.type === "application/pdf") ? "pdf" : "foto");
      } else if (c.texto) {
        setTexto(c.texto);
        setTipo("texto");
      }
    });
  }, []);

  const tipoErro = (e: unknown) => {
    if (e instanceof ApiError) return { codigo: e.codigo, msg: e.message };
    return { codigo: "", msg: "Não foi possível concluir. Confira a conexão e tente novamente." };
  };

  async function criarEmpresa() {
    const nome = (novaEmpresa ?? "").trim();
    if (!nome) return;
    try {
      const e = await api.call(api.client.POST("/precos-concorrentes/empresas", { body: { nome } }));
      await qc.invalidateQueries({ queryKey: ["precos-empresas"] });
      setEmpresaId(e.id);
      setNovaEmpresa(null);
    } catch (e) {
      setErro(tipoErro(e));
    }
  }

  const adicionar = async (lista: FileList | null) => {
    if (!lista) return;
    const novos = [...lista].slice(0, MAX_PAGINAS - arquivos.length);
    setArquivos((a) => [...a, ...novos]);
    if (entrada.current) entrada.current.value = "";
  };

  function abrirConferencia(e: Envio) {
    setEnvio(e);
    setLinhas(e.linhas.map((l) => novaLinha({ nome: l.nome, lido: l.lido ?? "", preco: textoCentavos(l.preco_centavos), qtd: l.qtd, unidade: l.unidade, itemId: l.item_id ?? undefined, itemNome: l.item_nome, fotoId: l.foto_id ?? undefined, ligacao: l.ligacao })));
  }

  const dadosOk = () => {
    if (!empresaId) return "Selecione o concorrente.";
    if (tipo === "texto" && !texto.trim()) return "Cole o texto do encarte.";
    if (tipo !== "texto" && arquivos.length === 0) return "Adicione ao menos uma página.";
    if (ate && de && ate < de) return "A data final da validade é anterior à inicial.";
    return "";
  };

  async function ler() {
    const m = dadosOk();
    if (m) return setErro({ codigo: "", msg: m });
    setErro(null);
    setLendo(true);
    try {
      if (!aberto.current) {
        const e = await api.call(api.client.POST("/precos-concorrentes/envios", { body: { empresa_id: empresaId, tipo, valido_de: de || undefined, valido_ate: ate || undefined, texto: tipo === "texto" ? texto : undefined } }));
        aberto.current = { id: e.id, enviadas: 0 };
      }
      const a = aberto.current;
      if (tipo !== "texto") {
        for (let i = a.enviadas; i < arquivos.length; i++) {
          await api.upload(`/precos-concorrentes/envios/${a.id}/paginas`, await reduzirImagem(arquivos[i]));
          a.enviadas = i + 1;
        }
      }
      const lido = await api.call(api.client.POST("/precos-concorrentes/envios/{id}/ler", { params: { path: { id: a.id } } }));
      void qc.invalidateQueries({ queryKey: ["precos-gasto"] });
      abrirConferencia(lido);
    } catch (e) {
      void qc.invalidateQueries({ queryKey: ["precos-gasto"] });
      setErro(tipoErro(e));
    } finally {
      setLendo(false);
    }
  }

  async function lancarAMao() {
    if (!empresaId) return setErro({ codigo: "", msg: "Selecione o concorrente." });
    setErro(null);
    try {
      const e = await api.call(api.client.POST("/precos-concorrentes/envios", { body: { empresa_id: empresaId, tipo: "manual", valido_de: de || undefined, valido_ate: ate || undefined } }));
      setEnvio(e);
      setLinhas([novaLinha()]);
    } catch (e) {
      setErro(tipoErro(e));
    }
  }

  function terminar() {
    setEnvio(null);
    setLinhas([]);
    setArquivos([]);
    setTexto("");
    aberto.current = null;
    void qc.invalidateQueries({ queryKey: ["precos"] });
    void qc.invalidateQueries({ queryKey: ["precos-gasto"] });
    onConcluido?.();
  }

  const marcadas = linhas.filter((l) => l.gravar);
  const precoInvalido = (l: LinhaEd) => !(centavosDe(l.preco) > 0);
  async function gravar() {
    if (!envio) return;
    if (marcadas.length === 0) return;
    if (marcadas.some((l) => !l.nome.trim() || precoInvalido(l))) {
      setErro({ codigo: "", msg: "Confira o nome e o preço das linhas marcadas." });
      return;
    }
    setErro(null);
    setGravando(true);
    try {
      const r = await api.call(api.client.POST("/precos-concorrentes/envios/{id}/gravar", { params: { path: { id: envio.id } }, body: { linhas: marcadas.map((l) => ({ nome: l.nome.trim(), lido: l.lido, preco_centavos: centavosDe(l.preco), qtd: l.qtd, unidade: l.unidade || "un", item_id: l.itemId })) } }));
      toast(`${r.linhas_gravadas} ${r.linhas_gravadas === 1 ? "preço registrado" : "preços registrados"} de ${envio.empresa}`);
      terminar();
    } catch (e) {
      setErro(tipoErro(e));
    } finally {
      setGravando(false);
    }
  }

  async function descartar() {
    if (!envio) return;
    if (!(await confirm("Descartar este envio?", "Nenhum preço será registrado. O gasto da leitura continua sendo computado no teto do dia.", "Descartar", true))) return;
    try {
      await api.call(api.client.POST("/precos-concorrentes/envios/{id}/descartar", { params: { path: { id: envio.id } } }));
      terminar();
    } catch (e) {
      setErro(tipoErro(e));
    }
  }

  async function verEncarte() {
    if (!envio) return;
    const w = window.open("", "_blank");
    try {
      const { blob } = await api.download(`/precos-concorrentes/envios/${envio.id}/paginas/1`);
      abrirBlobEmAba(blob, { aba: w, tempoMs: 120_000, seBloqueada: (url) => { window.location.href = url; } });
    } catch (e) {
      w?.close();
      toast(msgFixa(e, "Não foi possível abrir o encarte."), "erro");
    }
  }

  const mudar = (chave: number, p: Partial<LinhaEd>) => setLinhas((ls) => ls.map((l) => (l.chave === chave ? { ...l, ...p } : l)));

  // ---------- conferência ----------
  if (envio) {
    const lidas = envio.linhas_lidas;
    return (
      <div className="pc" data-testid="precos-conferencia">
        {envio.tipo === "manual" ? (
          <div className="pc-alert info"><Info size={18} /><div><b>Lançamento manual.</b> Digite o produto e o preço da embalagem cheia, como está no encarte.</div></div>
        ) : lidas > 0 ? (
          <div className="pc-alert info"><Sparkle size={18} /><div><b>A IA leu {lidas} {lidas === 1 ? "preço" : "preços"}.</b> Confira cada um antes de salvar: corrija o que estiver incorreto e vincule ao produto do cadastro.</div></div>
        ) : (
          <div className="pc-alert warn"><Warning size={18} /><div>{envio.aviso || "A IA não encontrou preços neste encarte."} É possível lançar os preços manualmente abaixo.</div></div>
        )}
        <div className="pc-lab">
          <span>{envio.empresa}{envio.valido_de ? ` · ${dataCurta(envio.valido_de)}${envio.valido_ate ? ` a ${dataCurta(envio.valido_ate)}` : ""}` : ""}</span>
          {envio.paginas > 0 && <button type="button" className="pc-link" onClick={() => void verEncarte()}>Ver o encarte</button>}
        </div>
        {erro && <div className="pc-alert err" role="alert"><Warning size={18} /><div>{erro.msg}</div></div>}
        <div className="pc-conf">
          {linhas.map((l) => {
            const combo = l.qtd > 1;
            const naoComparavel = (l.unidade.trim().toLowerCase() || "un") !== "un" && l.qtd < 2;
            const duvida = !l.itemId || combo || naoComparavel;
            const unit = Math.round(centavosDe(l.preco) / Math.max(l.qtd, 1));
            return (
              <div key={l.chave} className={`pc-lin ${duvida ? "duvida" : ""} ${l.gravar ? "" : "fora"}`} data-testid="precos-linha">
                <label className="pc-ck"><input type="checkbox" checked={l.gravar} aria-label={`Registrar ${l.nome || "linha"}`} onChange={(e) => mudar(l.chave, { gravar: e.target.checked })} /></label>
                <div className="corpo">
                  <div className="grade">
                    <Field label="Produto" className="nome"><Input value={l.nome} maxLength={200} onChange={(e) => mudar(l.chave, { nome: e.target.value })} /></Field>
                    <Field label={combo ? `Preço (${l.qtd} un)` : "Preço"}><Input kind="moeda" value={l.preco} aria-invalid={l.gravar && precoInvalido(l)} onChange={(e) => mudar(l.chave, { preco: e.target.value })} /></Field>
                    <Field label="Qtd."><Input kind="inteiro" value={String(l.qtd)} onChange={(e) => mudar(l.chave, { qtd: Math.min(1000, Math.max(1, Number(digits(e.target.value)) || 1)) })} /></Field>
                    <Field label="Unid."><Input value={l.unidade} maxLength={12} onChange={(e) => mudar(l.chave, { unidade: e.target.value })} /></Field>
                  </div>
                  {l.lido && <span className="lido">lido: «{l.lido}»</span>}
                  <div className="ligacao">
                    <FotoProduto id={l.fotoId} w={96} className="cp-foto-mini" />
                    {l.itemId ? (
                      <><span className={`pc-tag ${l.ligacao === "sugerida" ? "sug" : ""}`}>{l.itemNome || "Produto vinculado"}{l.ligacao === "sugerida" ? " · sugerido" : ""}</span><button type="button" className="pc-link" onClick={() => setTrocando(l.chave)}>alterar</button></>
                    ) : (
                      <><span className="pc-tag sem"><Warning size={13} />Sem produto vinculado</span><button type="button" className="pc-link" onClick={() => setTrocando(l.chave)}>Vincular a um produto…</button></>
                    )}
                    {naoComparavel && <span className="pc-tag sem" data-testid="precos-nao-comparavel"><Warning size={13} />Não comparável: informe a quantidade de unidades na embalagem (Qtd.) ou use «un». Não entra no ranking</span>}
                    {combo && (
                      <><span className="pc-tag sem">Combo: preço de {l.qtd} unidades</span>{unit > 0 && <button type="button" className="pc-link" onClick={() => mudar(l.chave, { preco: textoCentavos(unit), qtd: 1, unidade: "un" })}>usar {brlCentavos(unit)} por unidade</button>}</>
                    )}
                  </div>
                </div>
              </div>
            );
          })}
        </div>
        <button type="button" className="btn" onClick={() => setLinhas((ls) => [...ls, novaLinha()])}><Plus className="ic" />Adicionar linha</button>
        <div className="pc-rodape">
          <Button className="primary pc-big" carregando={gravando} disabled={marcadas.length === 0} onClick={() => void gravar()} data-testid="precos-gravar">
            <CheckCircle className="ic" />Salvar {marcadas.length} {marcadas.length === 1 ? "preço" : "preços"}
          </Button>
          <Button className="ghost" onClick={() => void descartar()}>Descartar este envio</Button>
        </div>
        <SeletorItem aberto={trocando !== null} onFechar={() => setTrocando(null)} onEscolher={(it) => { if (trocando !== null) mudar(trocando, { itemId: it?.id, itemNome: it?.nome, fotoId: it?.foto_id ?? undefined, ligacao: undefined }); setTrocando(null); }} />
        {confirmacao}
      </div>
    );
  }

  // ---------- envio ----------
  const teto = gasto.data?.teto_atingido ?? false;
  const semIA = gasto.data ? !gasto.data.leitura_ia : false;
  const semVisao = erro?.codigo === "ia-sem-visao";
  const aceita = tipo === "pdf" ? "application/pdf" : "image/*";
  return (
    <div className="pc" data-testid="precos-envio">
      <div className="pc-card">
        <Field label="Concorrente">
          {empresas.isPending ? <Spinner /> : (
            <Select value={novaEmpresa !== null ? "__nova__" : empresaId} onChange={(e) => (e.target.value === "__nova__" ? setNovaEmpresa("") : (setNovaEmpresa(null), setEmpresaId(e.target.value)))} aria-label="Concorrente" data-testid="precos-empresa"
              options={[...ativas.map((e) => ({ value: e.id, label: e.nome })), ...(can("precos.concorrentes.criar") ? [{ value: "__nova__", label: "+ Nova empresa…" }] : [])]} placeholder={ativas.length || opcoesFalharam(empresas) ? undefined : "Nenhum concorrente ainda"} />
          )}
          <ErroOpcoes q={empresas} oque="os concorrentes" />
        </Field>
        {novaEmpresa !== null && (
          <div className="pc-nova">
            <Field label="Nome do concorrente"><Input value={novaEmpresa} maxLength={120} autoFocus onChange={(e) => setNovaEmpresa(e.target.value)} data-testid="precos-nova-empresa" /></Field>
            <button type="button" className="btn primary" disabled={!novaEmpresa.trim()} onClick={() => void criarEmpresa()}>Salvar</button>
          </div>
        )}
        <div className="f">
          <span>Formato disponível</span>
          <div className="pc-fontes" role="group" aria-label="Tipo de envio">
            {FONTES.map(({ tipo: t, rotulo, icone: Ic }) => (
              <button key={t} type="button" aria-pressed={tipo === t} onClick={() => (setTipo(t), setArquivos([]), setErro(null))}><Ic />{rotulo}</button>
            ))}
          </div>
        </div>
        {tipo === "texto" ? (
          <Field label="Texto do encarte" hint="Cole o conteúdo do WhatsApp ou do site: uma oferta por linha.">
            <textarea className="in" rows={6} value={texto} maxLength={60000} onChange={(e) => setTexto(e.target.value)} data-testid="precos-texto" />
          </Field>
        ) : (
          <div className="pc-pags">
            {arquivos.map((a, i) => (
              <div className="pc-pag" key={`${a.name}-${i}`}>
                <Miniatura arq={a} />
                <button type="button" className="x" aria-label={`Remover a página ${i + 1}`} onClick={() => setArquivos((l) => l.filter((_, j) => j !== i))}><X size={16} /></button>
              </div>
            ))}
            {arquivos.length < MAX_PAGINAS && (
              <button type="button" className="pc-add" onClick={() => entrada.current?.click()} data-testid="precos-add-pagina"><Plus size={20} /><span>Página</span></button>
            )}
            <input ref={entrada} type="file" hidden multiple accept={aceita} capture={tipo === "foto" ? "environment" : undefined} onChange={(e) => void adicionar(e.target.files)} data-testid="precos-arquivo" />
          </div>
        )}
        <div className="pc-datas">
          <Field label="Ofertas de"><Input type="date" value={de} onChange={(e) => setDe(e.target.value)} /></Field>
          <Field label="Até"><Input type="date" value={ate} onChange={(e) => setAte(e.target.value)} /></Field>
        </div>
        <CaixaGasto />
        {erro && (
          semVisao ? (
            <div className="pc-alert info" role="alert"><Info size={18} /><div>{erro.msg} Selecione «Texto» acima e cole o texto do encarte.</div></div>
          ) : (
            <div className={`pc-alert ${erro.codigo === "teto-ia" ? "warn" : "err"}`} role="alert" data-testid="precos-erro"><Warning size={18} /><div>{erro.msg}</div></div>
          )
        )}
        {teto && !erro && gasto.data && <div className="pc-alert warn" role="status" data-testid="precos-teto-aviso"><Warning size={18} /><div><b>O teto de IA de hoje ({usd(gasto.data.teto_diario_microusd)}) foi atingido.</b> A leitura automática retorna amanhã. Até lá, lance os preços manualmente.</div></div>}
        {semIA && !erro && <div className="pc-alert info"><Info size={18} /><div>A leitura por IA não está configurada. Lance os preços manualmente.</div></div>}
        {teto || semIA || erro?.codigo === "teto-ia" ? (
          <button type="button" className="btn primary pc-big" onClick={() => void lancarAMao()} data-testid="precos-a-mao"><PencilSimple className="ic" />Lançar os preços manualmente</button>
        ) : (
          <>
            <Button className="primary pc-big" carregando={lendo} onClick={() => void ler()} data-testid="precos-ler">
              <Sparkle className="ic" />Ler com IA
            </Button>
            {lendo && <div className="pc-lendo" role="status" aria-live="polite"><b style={{ fontSize: 13.5 }}>Lendo o encarte…</b><span className="pc-sk" style={{ width: "70%" }} /><span className="pc-sk" style={{ width: "45%" }} /><span className="muted" style={{ fontSize: 12.5 }}>Leva cerca de 20 segundos.</span></div>}
            <button type="button" className="pc-link" onClick={() => void lancarAMao()} data-testid="precos-a-mao">ou lançar os preços manualmente</button>
          </>
        )}
      </div>
      {confirmacao}
    </div>
  );
}

/** Escolhe o produto do cadastro que o concorrente também vende (a IA só sugere). */
export function SeletorItem({ aberto, onFechar, onEscolher }: { aberto: boolean; onFechar: () => void; onEscolher: (it: { id: string; nome: string; foto_id?: string | null } | null) => void }) {
  const [q, setQ] = useState("");
  const qd = useDebouncedValor(q.trim(), 250);
  const busca = useQuery({
    queryKey: ["precos-item-busca", qd],
    enabled: aberto,
    queryFn: () => api.call(api.client.GET("/produtos", { params: { query: { q: qd || undefined, per_page: 20, ativo: "true", sort: "nome" } } })),
  });
  const { data, isFetching } = busca;
  return (
    <Sheet open={aberto} onClose={onFechar} title="Vincular a um produto">
      <div className="pc-busca-it">
        <Field label="Buscar produto"><Input value={q} autoFocus placeholder="Nome, código ou código de barras" onChange={(e) => setQ(e.target.value)} data-testid="precos-busca-item" /></Field>
        {isFetching && !data ? <Spinner /> : estadoDaLista(busca, false) === "erro" ? <ErroCarregar q={busca} oque="os produtos" /> : (
          <ul>
            {(data?.items ?? []).filter((i) => !i.possui_variacoes).map((i) => (
              <li key={i.id}><button type="button" onClick={() => onEscolher({ id: i.id, nome: i.nome, foto_id: i.foto_id })}><FotoProduto id={i.foto_id} w={96} className="cp-foto-mini" /><span className="nm">{i.nome}</span><span className="muted num">{i.valor_venda ? brlCentavos(paraCentavos(Number(i.valor_venda))) : ""}</span></button></li>
            ))}
            {data && data.items.length === 0 && <li className="muted">Nenhum produto encontrado.</li>}
          </ul>
        )}
        <button type="button" className="btn ghost" onClick={() => onEscolher(null)}><MagnifyingGlass className="ic" />Manter sem produto vinculado</button>
      </div>
    </Sheet>
  );
}
