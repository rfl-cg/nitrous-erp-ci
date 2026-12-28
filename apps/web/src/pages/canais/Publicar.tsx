import { msgFixa, msgErro, msgErroLeitura } from "../../lib/erro";
import { useDebouncedValor } from "../../lib/debounce";
import { ArrowRight, CheckCircle, Image as ImageIcon, Info, WarningCircle, X } from "@phosphor-icons/react";
import { type Schemas } from "@nitrous/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useRef, useState } from "react";
import { brl, digits } from "../../lib/format";
import { novoId } from "../../lib/id";
import { linkWeb } from "../../lib/links";
import { api } from "../../lib/session";
import { Button, Drawer, Field, Input, Select, Spinner, Switch, useToast } from "../../ui/ui";
import { ErroCarregar, erroDoDetalhe } from "../../ui/ErroCarregar";
import { BuscaSelect, useImagem } from "../itens/comum";
import { ErroContas, MarcaCanal, Selo, useContas } from "./comum";
import { numeroPlano, parseNum, virgula } from "../../lib/numeros";
import { RAIZ_CAMADA, SELETOR_ERRO_COM_MENSAGEM, useIrParaErro } from "../../lib/ir-para-erro";
import { CelulaProduto } from "../../ui/LinhaProduto";
import { FotoProduto } from "../../ui/FotoProduto";

// CV-08: «Publicar anúncio». Gaveta em três passos (produto e anúncio, preço e estoque, revisão) que publica um produto do Nitrous
// como anúncio novo no canal. Os atributos obrigatórios vêm da categoria; os erros do canal voltam no campo certo.

type Opcoes = Schemas["OpcoesPublicacao"];
type Publicacao = Schemas["Publicacao"];
type Atributo = Schemas["AtributoPublicacao"];
type ValorAtributo = { valor: string; valorId: string; unidade: string };
type ProdutoBusca = { id: string; nome: string; codigo: string; foto_id?: string | null };

const PASSOS = ["Produto e anúncio", "Preço e estoque", "Revisão"];
const decPonto = (s: string) => { const n = parseNum(s); return Number.isFinite(n) ? n : 0; };

// acao-sem-aviso:ok é a busca do BuscaSelect (ui/BuscaCampo.tsx), que já trata a rejeição e avisa «Não foi possível buscar agora»
const buscarProdutos = async (q: string): Promise<ProdutoBusca[]> => {
  const r = await api.call(api.client.GET("/produtos", { params: { query: { q, per_page: 10, ativo: "true" } } }));
  return r.items.filter((i) => !i.possui_variacoes).map((i) => ({ id: i.id, nome: i.nome, codigo: i.codigo, foto_id: i.foto_id }));
};

/** Em qual passo cada campo do erro aparece. */
const passoDoCampo = (c: string) => (c === "preco" || c === "quantidade" || c === "tipo_anuncio" || c === "condicao" || c === "frete" ? 1 : 0);

function Miniatura({ id, marcada, onToggle, nome }: { id: string; marcada: boolean; onToggle: () => void; nome: string }) {
  const url = useImagem(id);
  return (
    <button type="button" className={`cv-pub-foto ${marcada ? "on" : ""}`} onClick={onToggle} aria-pressed={marcada} aria-label={`${marcada ? "Remover" : "Usar"} a foto ${nome}`}>
      {url ? <img src={url} alt="" /> : <ImageIcon className="ic" />}
      <span className="cv-pub-ck" aria-hidden="true">{marcada ? <CheckCircle weight="fill" /> : null}</span>
    </button>
  );
}

function CampoAtributo({ a, v, erro, onChange }: { a: Atributo; v: ValorAtributo; erro?: string; onChange: (v: ValorAtributo) => void }) {
  const rotulo = <>{a.nome}{a.obrigatorio && <abbr title="Obrigatório nesta categoria" className="cv-req"> *</abbr>}</>;
  const dica = a.dica || undefined;
  if (a.tipo === "lista" || a.tipo === "booleano")
    return (
      <Field label={rotulo} error={erro} hint={dica}>
        <Select value={v.valorId} onChange={(e) => onChange({ ...v, valorId: e.target.value })} placeholder="Selecione…" options={(a.opcoes ?? []).map((o) => ({ value: o.id, label: o.nome }))} data-testid={`pub-attr-${a.id}`} />
      </Field>
    );
  if (a.tipo === "numero_unidade")
    return (
      <Field label={rotulo} error={erro} hint={dica}>
        <div className="cv-pub-un">
          <Input kind="decimal" value={v.valor} onChange={(e) => onChange({ ...v, valor: e.target.value })} data-testid={`pub-attr-${a.id}`} />
          <select aria-label={`Unidade de ${a.nome}`} value={v.unidade} onChange={(e) => onChange({ ...v, unidade: e.target.value })}>
            <option value="">Unidade</option>
            {(a.unidades ?? []).map((u) => <option key={u} value={u}>{u}</option>)}
          </select>
        </div>
      </Field>
    );
  return (
    <Field label={rotulo} error={erro} hint={dica}>
      <Input kind={a.tipo === "numero" ? "decimal" : "texto"} value={v.valor} maxLength={a.tamanho_max || undefined} onChange={(e) => onChange({ ...v, valor: e.target.value })} data-testid={`pub-attr-${a.id}`} />
    </Field>
  );
}

/** Acompanha a publicação enviada: pendente e enviando giram; publicada e falhou fecham a conversa. */
function Andamento({ id, onCorrigir, onFechar }: { id: string; onCorrigir: (campos: Record<string, string>) => void; onFechar: () => void }) {
  const qc = useQueryClient();
  // refazer uma publicação que falhou usa o MESMO id: a consulta de cada tentativa é nova, senão o «falhou» antigo ficaria no cache
  const [tentativa] = useState(() => Date.now());
  const q = useQuery({
    queryKey: ["canais", "publicacao", id, tentativa],
    gcTime: 0,
    queryFn: () => api.call(api.client.GET("/canais/publicacoes/{id}", { params: { path: { id } } })),
    refetchInterval: (query) => (["publicada", "falhou"].includes(query.state.data?.estado ?? "") ? false : 1500),
  });
  const p = q.data;
  useEffect(() => { if (p?.estado === "publicada") qc.invalidateQueries({ queryKey: ["canais"] }); }, [p?.estado, qc]);
  // UX-27: o andamento não carregou; sem isto a gaveta ficava girando sem fim
  if (erroDoDetalhe(q)) return <div className="cv-dr-centro"><ErroCarregar q={q} oque="o andamento da publicação" /></div>;
  if (!p) return <div className="cv-dr-centro"><Spinner /></div>;
  if (p.estado === "publicada")
    return (
      <div className="cv-pub-fim" data-testid="pub-publicada">
        <CheckCircle className="ic gde ok" weight="fill" />
        <h3>Anúncio publicado</h3>
        <p>O anúncio <b className="mono">{p.ext_id}</b> foi criado no canal e já está vinculado ao produto. O estoque e o preço seguem as regras da conta.</p>
        <div className="cv-acoes-linha">
          {linkWeb(p.permalink) && <a className="btn" href={linkWeb(p.permalink)} target="_blank" rel="noreferrer noopener">Abrir no canal</a>}
          <Button className="primary" onClick={onFechar}>Concluir</Button>
        </div>
      </div>
    );
  if (p.estado === "falhou")
    return (
      <div className="cv-pub-fim" data-testid="pub-falhou">
        <WarningCircle className="ic gde bad" weight="fill" />
        <h3>O canal não publicou o anúncio</h3>
        <p>{p.erro}</p>
        {p.campos && <ul className="cv-pub-erros">{Object.entries(p.campos).map(([c, m]) => <li key={c}>{m}</li>)}</ul>}
        <div className="cv-acoes-linha"><Button className="primary" onClick={() => onCorrigir(p.campos ?? {})} data-testid="pub-corrigir">Corrigir e publicar novamente</Button></div>
      </div>
    );
  return (
    <div className="cv-pub-fim" data-testid="pub-enviando" role="status" aria-live="polite">
      <Spinner label="Publicando" />
      <h3>Publicando no canal…</h3>
      <p>As fotos são enviadas e o anúncio é criado. É possível fechar esta janela: o andamento aparece na lista de anúncios.</p>
      <Selo tom="wait">{p.estado === "enviando" ? "Enviando" : "Na fila"}</Selo>
    </div>
  );
}

export function PublicarAnuncio({ aberto, itemInicial, onFechar }: { aberto: boolean; itemInicial?: string | null; onFechar: () => void }) {
  const toast = useToast();
  const qc = useQueryClient();
  const contas = useContas(aberto);
  const conectadas = useMemo(() => (contas.data ?? []).filter((c) => c.situacao === "conectada"), [contas.data]);
  const [passo, setPasso] = useState(0);
  const [item, setItem] = useState<ProdutoBusca | null>(null);
  const [contaId, setContaId] = useState("");
  const [titulo, setTitulo] = useState("");
  const [descricao, setDescricao] = useState("");
  const [categoria, setCategoria] = useState<{ id: string; caminho: string[] } | null>(null);
  const [atrs, setAtrs] = useState<Record<string, ValorAtributo>>({});
  const [verOpcionais, setVerOpcionais] = useState(false);
  const [fotos, setFotos] = useState<string[] | null>(null);
  const [precoTxt, setPrecoTxt] = useState("");
  const [tipo, setTipo] = useState("");
  const [condicao, setCondicao] = useState("");
  const [envio, setEnvio] = useState("");
  const [gratis, setGratis] = useState(false);
  const [retirada, setRetirada] = useState(false);
  const [qtdTxt, setQtdTxt] = useState("");
  const [erros, setErros] = useState<Record<string, string>>({});
  // UX-22c: na gaveta (camada) e com o passo certo; a categoria e as fotos marcam o erro com `small.err`
  const irParaErro = useIrParaErro(SELETOR_ERRO_COM_MENSAGEM, RAIZ_CAMADA);
  const [pubId, setPubId] = useState<string | null>(null);
  const chave = useRef(novoId());
  const tituloEdit = useRef(false);

  // cada abertura começa do zero; o produto pode vir pronto (ficha do produto)
  useEffect(() => {
    if (!aberto) return;
    chave.current = novoId();
    tituloEdit.current = false;
    setPasso(0); setItem(null); setTitulo(""); setDescricao(""); setCategoria(null); setAtrs({}); setVerOpcionais(false); setFotos(null);
    setPrecoTxt(""); setTipo(""); setCondicao(""); setEnvio(""); setGratis(false); setRetirada(false); setQtdTxt(""); setErros({}); setPubId(null);
  }, [aberto, itemInicial]);
  useEffect(() => {
    if (aberto && itemInicial) api.call(api.client.GET("/produtos/{id}", { params: { path: { id: itemInicial } } })).then((p) => setItem({ id: p.id, nome: p.nome, codigo: p.codigo, foto_id: p.fotos?.[0]?.id })).catch((e) => toast(msgFixa(e, "Não foi possível carregar o item do link. Selecione o item na lista."), "erro"));
  }, [aberto, itemInicial, toast]);
  useEffect(() => { if (aberto && !contaId && conectadas.length) setContaId(conectadas[0]!.id); }, [aberto, conectadas, contaId]);

  const precoDig = useDebouncedValor(precoTxt, 400);
  const opcoes = useQuery({
    queryKey: ["canais", "pub-opcoes", contaId, item?.id, categoria?.id ?? "", precoDig],
    enabled: aberto && !!contaId && !!item && !pubId,
    queryFn: () => api.call(api.client.GET("/canais/publicacao/opcoes", { params: { query: { conta_id: contaId, item_id: item!.id, categoria_id: categoria?.id || undefined, preco: precoDig ? String(decPonto(precoDig)) : undefined } } })),
    staleTime: 15_000,
    // mudar só o preço refaz a consulta (a tarifa depende dele) sem derrubar o formulário; trocar produto, conta ou categoria começa limpo
    placeholderData: (anterior, consultaAnterior) => (consultaAnterior && [2, 3, 4].every((i) => consultaAnterior.queryKey[i] === ["canais", "pub-opcoes", contaId, item?.id, categoria?.id ?? ""][i]) ? anterior : undefined),
  });
  const op: Opcoes | undefined = opcoes.data;
  const erroOpcoes = opcoes.isError ? msgErroLeitura(opcoes.error, "Não foi possível consultar o canal. Tente novamente.") : "";

  // dados do produto entram uma vez, quando chegam
  const iniciado = useRef("");
  useEffect(() => { iniciado.current = ""; }, [aberto, item?.id, contaId]);
  useEffect(() => {
    if (!op || iniciado.current === `${op.item_id}${op.conta_id}`) return;
    iniciado.current = `${op.item_id}${op.conta_id}`;
    if (!tituloEdit.current) setTitulo(op.titulo_sugerido);
    setDescricao(op.descricao);
    setFotos(op.fotos.map((f) => f.id));
  }, [op]);
  // atributos sugeridos e padrões das listas, ao carregar a categoria
  useEffect(() => {
    if (!op?.categoria) return;
    setAtrs((a) => {
      const n = { ...a };
      for (const x of op.atributos) if (!n[x.id]) n[x.id] = { valor: x.sugestao ?? "", valorId: "", unidade: "" };
      return n;
    });
    setTipo((t) => t || op.tipos_anuncio[0]?.id || "");
    setCondicao((c) => c || op.condicoes[0]?.id || "");
    setEnvio((e) => e || op.envios[0]?.id || "");
    // eslint-disable-next-line react-hooks/exhaustive-deps -- o gatilho é a troca de categoria (o id), não o objeto `op.categoria`
  }, [op?.categoria?.id, op?.atributos, op?.tipos_anuncio, op?.condicoes, op?.envios]);

  // categorias sugeridas pelo título (só enquanto nenhuma foi escolhida)
  const tituloDig = useDebouncedValor(titulo.trim(), 600);
  const sugestoes = useQuery({
    queryKey: ["canais", "pub-categorias", contaId, tituloDig],
    enabled: aberto && !!contaId && tituloDig.length >= 3 && !categoria && !pubId && !!item,
    queryFn: () => api.call(api.client.GET("/canais/publicacao/categorias", { params: { query: { conta_id: contaId, titulo: tituloDig } } })),
    staleTime: 60_000,
  });

  const corpo = (): Schemas["PublicarAnuncioIn"] => {
    const lista = (op?.atributos ?? []).flatMap((a) => {
      const v = atrs[a.id];
      if (!v || (!v.valor.trim() && !v.valorId)) return [];
      return [{ id: a.id, valor: v.valor.trim() || undefined, valor_id: v.valorId || undefined, unidade: v.unidade || undefined }];
    });
    const precoManual = precoTxt.trim() ? String(decPonto(precoTxt)) : undefined;
    return {
      conta_id: contaId, item_id: item?.id ?? "", chave: chave.current, categoria_id: categoria?.id ?? "", titulo: titulo.trim(), descricao: descricao.trim() || undefined,
      condicao: condicao || undefined, tipo_anuncio: tipo, preco: precoManual, quantidade: op && !op.controla_estoque && qtdTxt.trim() ? Number(qtdTxt) : undefined,
      foto_ids: fotos ?? undefined, atributos: lista, frete: { modo: envio || undefined, frete_gratis: gratis || undefined, retirada_local: retirada || undefined },
    };
  };

  const previa = useMutation({
    mutationFn: () => api.call(api.client.POST("/canais/anuncios/publicar/previa", { body: corpo() })),
    onSuccess: (r) => setErros(r.campos ?? {}),
    onError: (e) => toast(msgErro(e)),
  });
  const publicar = useMutation({
    mutationFn: () => api.call(api.client.POST("/canais/anuncios/publicar", { body: corpo() })),
    onSuccess: (r: Publicacao) => { setPubId(r.id); qc.invalidateQueries({ queryKey: ["canais", "publicacoes"] }); },
    onError: (e) => {
      const campos = (e as { fields?: Record<string, string> }).fields ?? {};
      if (Object.keys(campos).length) {
        setErros(campos);
        setPasso(Math.min(...Object.keys(campos).map(passoDoCampo)));
        irParaErro();
      } else toast(msgErro(e));
    },
  });

  const localPasso0 = () => {
    const e: Record<string, string> = {};
    if (!item) e.item_id = "Selecione o produto.";
    if (!titulo.trim()) e.titulo = "Informe o título do anúncio.";
    else if (op?.titulo_max && [...titulo.trim()].length > op.titulo_max) e.titulo = `O canal aceita até ${op.titulo_max} caracteres.`;
    if (!categoria) e.categoria = "Selecione a categoria do anúncio.";
    for (const a of op?.atributos ?? []) {
      const v = atrs[a.id];
      if (a.obrigatorio && (!v || (!v.valor.trim() && !v.valorId))) e[`atributos.${a.id}`] = "Obrigatório nesta categoria.";
    }
    if (!(fotos ?? []).length) e.fotos = "Selecione pelo menos uma foto: o canal não aceita anúncio sem foto.";
    return e;
  };
  const avancar = () => {
    if (passo === 0) {
      const e = localPasso0();
      setErros(e);
      if (Object.keys(e).length) return irParaErro();
      setPasso(1);
    } else if (passo === 1) {
      setErros({});
      setPasso(2);
      previa.mutate();
    }
  };
  const voltarCorrigir = () => {
    const c = Object.keys(erros);
    setPasso(c.length ? Math.min(...c.map(passoDoCampo)) : 0);
    if (c.length) irParaErro();
  };

  const tipoSel = op?.tipos_anuncio.find((t) => t.id === tipo);
  const precoNum = precoTxt.trim() ? decPonto(precoTxt) : Number(op?.preco_sugerido ?? 0);
  const tarifa = Number(tipoSel?.tarifa ?? 0);
  const custo = Number(op?.custo ?? 0);
  const sobra = precoNum - tarifa - custo;
  const obrigatorios = (op?.atributos ?? []).filter((a) => a.obrigatorio);
  const opcionais = (op?.atributos ?? []).filter((a) => !a.obrigatorio);
  const faltam = obrigatorios.filter((a) => { const v = atrs[a.id]; return !v || (!v.valor.trim() && !v.valorId); });
  const setAtr = (id: string, v: ValorAtributo) => { setAtrs((a) => ({ ...a, [id]: v })); setErros((e) => { if (!e[`atributos.${id}`]) return e; const { [`atributos.${id}`]: _, ...r } = e; return r; }); };

  return (
    <Drawer open={aberto} onClose={onFechar} label="Publicar anúncio">
      <div className="cv-drawer cv-pub" data-testid="publicar-anuncio">
        <header className="drawer-head">
          <div className="row1">
            <MarcaCanal canal={conectadas.find((c) => c.id === contaId)?.canal ?? "ml"} />
            <div className="cv-dr-tit"><h2>Publicar anúncio</h2><p>{item ? item.nome : "Do produto para um anúncio novo no canal"}</p></div>
            <div className="tools"><button className="icon-btn" onClick={onFechar} aria-label="Fechar"><X className="ic" /></button></div>
          </div>
        </header>
        {pubId ? (
          <div className="drawer-body cv-dr-corpo"><Andamento id={pubId} onCorrigir={(campos) => { setPubId(null); setErros(campos); setPasso(0); irParaErro(); }} onFechar={onFechar} /></div>
        ) : (
          <>
            <div className="drawer-body cv-dr-corpo">
              <div className="cv-steps" aria-hidden="true">{PASSOS.map((_, i) => <i key={i} className={i <= passo ? "on" : ""} />)}</div>
              <div className="cv-steps-l"><span>Passo <b>{passo + 1}</b> de 3</span><span>{PASSOS[passo]}</span></div>

              {passo === 0 && (
                <>
                  {!itemInicial && (
                    <Field como="div" label="Produto do Nitrous" error={erros.item_id}>
                      {item ? (
                        <div className="cv-prod-sel" data-testid="pub-produto">
                          <FotoProduto id={item.foto_id} w={96} className="cp-foto-mini" /><b>{item.nome}</b>
                          <button className="icon-btn" onClick={() => { setItem(null); setCategoria(null); setAtrs({}); }} aria-label="Alterar o produto"><X className="ic" /></button>
                        </div>
                      ) : <BuscaSelect<ProdutoBusca> label="Produto a publicar" placeholder="Buscar por nome, código ou código de barras" buscar={buscarProdutos} onPick={setItem} render={(p) => <CelulaProduto foto={p.foto_id}><b>{p.nome}</b> <small className="mono">{p.codigo}</small></CelulaProduto>} />}
                    </Field>
                  )}
                  {conectadas.length > 1 && (
                    <Field label="Conta do canal">
                      <Select value={contaId} onChange={(e) => { setContaId(e.target.value); setCategoria(null); setAtrs({}); }} options={conectadas.map((c) => ({ value: c.id, label: `${c.apelido} (${c.canal === "ml" ? "Mercado Livre" : c.canal})` }))} aria-label="Conta do canal" />
                    </Field>
                  )}
                  <ErroContas q={contas} />
                  {!contas.isLoading && !contas.isError && conectadas.length === 0 && <div className="cv-callout aviso" role="alert"><Info className="ic" /><div>Nenhuma conta de canal conectada. Conecte uma conta em Vendas online › Canais conectados para publicar.</div></div>}
                  {erroOpcoes && item && <p className="cv-erro" role="alert">{erroOpcoes}</p>}
                  {item && opcoes.isLoading && <div className="cv-dr-centro"><Spinner /></div>}
                  {op && (
                    <>
                      <Field label="Título do anúncio" req error={erros.titulo} hint={op.titulo_max ? `O canal limita o título a ${op.titulo_max} caracteres.` : undefined}>
                        <div className="cv-pub-tit">
                          <Input value={titulo} maxLength={op.titulo_max || undefined} onChange={(e) => { tituloEdit.current = true; setTitulo(e.target.value); }} data-testid="pub-titulo" />
                          {op.titulo_max ? <span className="cv-pub-cnt" aria-live="off">{[...titulo].length}/{op.titulo_max}</span> : null}
                        </div>
                      </Field>
                      <div className="f" data-testid="pub-categoria">
                        <span>Categoria <abbr className="cv-req" title="Obrigatório"> *</abbr></span>
                        {categoria ? (
                          <div className="cv-prod-sel">
                            <b className="cv-quebra">{categoria.caminho.join(" › ")}</b>
                            <button className="btn sm" onClick={() => { setCategoria(null); setAtrs({}); setTipo(""); setCondicao(""); setEnvio(""); }}>Alterar</button>
                          </div>
                        ) : sugestoes.isLoading || sugestoes.isFetching ? <div className="cv-pub-carga"><Spinner label="Buscando categorias" /> Buscando categorias pelo título…</div> : (
                          <ul className="cv-pub-cats" role="listbox" aria-label="Categorias sugeridas">
                            {(sugestoes.data ?? []).map((c) => (
                              <li key={c.id}><button type="button" role="option" aria-selected={false} onClick={() => { setCategoria({ id: c.id, caminho: c.caminho }); setErros((e) => ({ ...e, categoria: "" })); }} data-testid="pub-cat-opcao"><b>{c.nome}</b><small>{c.caminho.join(" › ")}</small></button></li>
                            ))}
                            {sugestoes.isError && <li className="cv-muted">Não foi possível sugerir a categoria agora.</li>}
                            {!sugestoes.isError && (sugestoes.data ?? []).length === 0 && <li className="cv-muted">{tituloDig.length < 3 ? "Digite o título para o canal sugerir a categoria." : "O canal não sugeriu categoria para este título. Altere o título."}</li>}
                          </ul>
                        )}
                        {erros.categoria && <small className="err">{erros.categoria}</small>}
                      </div>
                      {categoria && op.categoria && !op.categoria.folha && <div className="cv-callout aviso" role="alert"><WarningCircle className="ic" /><div>Esta categoria ainda tem subcategorias. Selecione uma categoria final.</div></div>}
                      {categoria && op.categoria?.folha && (
                        <>
                          {faltam.length > 0 && <div className="cv-callout aviso" data-testid="pub-faltam"><WarningCircle className="ic" /><div><b>{faltam.length} {faltam.length === 1 ? "atributo obrigatório falta" : "atributos obrigatórios faltam"}</b> nesta categoria: {faltam.map((a) => a.nome).join(", ")}.</div></div>}
                          <div className="cv-pub-grid">
                            {obrigatorios.map((a) => <CampoAtributo key={a.id} a={a} v={atrs[a.id] ?? { valor: "", valorId: "", unidade: "" }} erro={erros[`atributos.${a.id}`]} onChange={(v) => setAtr(a.id, v)} />)}
                          </div>
                          {opcionais.length > 0 && (
                            <>
                              <button type="button" className="cv-lnk" aria-expanded={verOpcionais} onClick={() => setVerOpcionais((x) => !x)}>{verOpcionais ? "Ocultar" : "Mostrar"} atributos opcionais ({opcionais.length})</button>
                              {(verOpcionais || opcionais.some((a) => erros[`atributos.${a.id}`])) && (
                                <div className="cv-pub-grid">{opcionais.map((a) => <CampoAtributo key={a.id} a={a} v={atrs[a.id] ?? { valor: "", valorId: "", unidade: "" }} erro={erros[`atributos.${a.id}`]} onChange={(v) => setAtr(a.id, v)} />)}</div>
                              )}
                            </>
                          )}
                        </>
                      )}
                      <div className="f">
                        <span>Fotos do produto <abbr className="cv-req" title="Obrigatório"> *</abbr></span>
                        {op.fotos.length === 0 ? <div className="cv-callout aviso" role="alert"><WarningCircle className="ic" /><div>O produto não tem foto. Adicione fotos na ficha do produto: o canal não aceita anúncio sem foto.</div></div> : (
                          <div className="cv-pub-fotos" role="group" aria-label="Fotos do anúncio">
                            {op.fotos.map((f) => <Miniatura key={f.id} id={f.id} nome={f.nome} marcada={(fotos ?? []).includes(f.id)} onToggle={() => setFotos((l) => { const a = l ?? []; return a.includes(f.id) ? a.filter((x) => x !== f.id) : op.fotos.map((x) => x.id).filter((x) => x === f.id || a.includes(x)); })} />)}
                          </div>
                        )}
                        <small className={erros.fotos ? "err" : "hint"}>{erros.fotos || `${(fotos ?? []).length} de ${op.fotos.length} fotos no anúncio · mínimo de 1`}</small>
                      </div>
                      <Field label="Descrição" hint="Texto simples; o canal não aceita formatação.">
                        <textarea rows={4} value={descricao} maxLength={50000} onChange={(e) => setDescricao(e.target.value)} data-testid="pub-descricao" />
                      </Field>
                    </>
                  )}
                </>
              )}

              {passo === 1 && op && (
                <>
                  <Field label="Preço do anúncio" error={erros.preco} hint={precoTxt.trim() ? "Preço fixo deste anúncio." : `Vazio usa a regra de preço da conta: ${brl(op.preco_sugerido)}.`}>
                    <Input kind="moeda" value={precoTxt} onChange={(e) => setPrecoTxt(e.target.value)} placeholder={virgula(op.preco_sugerido)} data-testid="pub-preco" />
                  </Field>
                  {op.preco_status !== "ok" && !precoTxt.trim() && <div className="cv-callout aviso"><WarningCircle className="ic" /><div>{op.preco_motivo || "O produto não tem preço pela regra da conta."}</div></div>}
                  <fieldset className="cv-pub-tipos">
                    <legend>Tipo de anúncio{erros.tipo_anuncio && <small className="err"> {erros.tipo_anuncio}</small>}</legend>
                    {op.tipos_anuncio.map((t) => (
                      <label key={t.id} className={`cv-pub-tipo ${tipo === t.id ? "on" : ""}`} data-testid="pub-tipo">
                        <input type="radio" name="tipo-anuncio" value={t.id} checked={tipo === t.id} onChange={() => setTipo(t.id)} />
                        <span><b>{t.nome}</b><small>Tarifa estimada de venda: {brl(t.tarifa)}</small></span>
                      </label>
                    ))}
                    {op.tipos_anuncio.length === 0 && <p className="cv-muted">O canal não informou os tipos de anúncio para este preço. Informe um preço maior que zero.</p>}
                  </fieldset>
                  <div className="cv-pub-calc" data-testid="pub-calculo">
                    <div><span>Preço no canal</span><b className="num">{brl(precoNum)}</b></div>
                    <div><span>Tarifa de venda ({tipoSel?.nome ?? "—"})</span><span className="num cv-neg">− {brl(tarifa)}</span></div>
                    <div><span>Custo do produto</span><span className="num cv-neg">− {brl(custo)}</span></div>
                    <div className="tt"><span>Margem por unidade</span><b className="num">{brl(sobra)}{precoNum > 0 ? ` · ${numeroPlano((sobra / precoNum) * 100, 1)}%` : ""}</b></div>
                  </div>
                  <div className="cv-grid2">
                    <Field label="Condição" error={erros.condicao}><Select value={condicao} onChange={(e) => setCondicao(e.target.value)} options={op.condicoes.map((c) => ({ value: c.id, label: c.nome }))} aria-label="Condição do produto" /></Field>
                    <Field label="Modo de envio" error={erros.frete}><Select value={envio} onChange={(e) => setEnvio(e.target.value)} options={op.envios.map((c) => ({ value: c.id, label: c.nome }))} aria-label="Modo de envio" /></Field>
                  </div>
                  <div className="cv-regras">
                    <div className="cv-regra"><div><b>Frete grátis para o comprador</b><small>O frete passa a ser pago pela empresa.</small></div><Switch checked={gratis} onChange={setGratis} label="Frete grátis" /></div>
                    <div className="cv-regra"><div><b>Permitir retirada no local</b><small>O comprador pode retirar na sua loja.</small></div><Switch checked={retirada} onChange={setRetirada} label="Retirada no local" /></div>
                  </div>
                  {op.controla_estoque ? (
                    <div className="cv-callout" data-testid="pub-estoque"><Info className="ic" /><div><b>Estoque no anúncio: {op.quantidade} un.</b> É o saldo da loja da conta, menos a reserva de segurança. Após a publicação, o Nitrous mantém o estoque do anúncio atualizado.{erros.quantidade && <p className="cv-neg">{erros.quantidade}</p>}</div></div>
                  ) : (
                    <Field label="Quantidade a anunciar" req error={erros.quantidade} hint="Este produto não controla estoque.">
                      <Input kind="inteiro" value={qtdTxt} onChange={(e) => setQtdTxt(digits(e.target.value))} data-testid="pub-qtd" />
                    </Field>
                  )}
                </>
              )}

              {passo === 2 && (
                <div data-testid="pub-revisao">
                  {previa.isPending && <div className="cv-dr-centro"><Spinner /></div>}
                  {previa.data && (
                    <>
                      <dl className="cv-kvl">
                        <div><dt>Produto</dt><dd><CelulaProduto foto={item?.foto_id}>{item?.nome}</CelulaProduto></dd></div>
                        <div><dt>Título</dt><dd>{previa.data.titulo}</dd></div>
                        <div><dt>Categoria</dt><dd className="cv-quebra">{previa.data.categoria}</dd></div>
                        <div><dt>Tipo de anúncio</dt><dd>{previa.data.tipo_anuncio_nome || "—"}{previa.data.tarifa ? ` · tarifa estimada ${brl(previa.data.tarifa)}` : ""}</dd></div>
                        <div><dt>Preço</dt><dd><b className="num">{brl(previa.data.preco)}</b></dd></div>
                        <div><dt>Estoque enviado</dt><dd>{previa.data.quantidade} un.</dd></div>
                        <div><dt>Fotos</dt><dd>{previa.data.fotos}</dd></div>
                        <div><dt>Condição e envio</dt><dd>{previa.data.condicao} · {previa.data.frete}</dd></div>
                        {previa.data.sobra && <div><dt>Margem por unidade</dt><dd className="num">{brl(previa.data.sobra)}</dd></div>}
                      </dl>
                      {Object.keys(erros).length > 0 ? (
                        <div className="cv-callout perigo" role="alert" data-testid="pub-pendencias"><WarningCircle className="ic" /><div><b>Corrija antes de publicar</b><ul className="cv-pub-erros">{Object.entries(erros).filter(([, m]) => m).map(([c, m]) => <li key={c}>{m}</li>)}</ul></div></div>
                      ) : (
                        <ul className="cv-pub-ok">
                          {["Título dentro do limite do canal", "Categoria final e atributos obrigatórios preenchidos", "Pelo menos uma foto", "Preço pela regra da conta, acima da margem mínima", "Saldo disponível para anunciar"].map((t) => <li key={t}><CheckCircle className="ic" weight="fill" />{t}</li>)}
                        </ul>
                      )}
                      {(previa.data.avisos ?? []).map((a) => <div key={a} className="cv-callout aviso"><Info className="ic" /><div>{a}</div></div>)}
                      <div className="cv-callout"><Info className="ic" /><div>O canal pode revisar o anúncio antes de ativá-lo. O estado aparece em Anúncios.</div></div>
                    </>
                  )}
                </div>
              )}
            </div>
            <footer className="cv-dr-foot">
              {passo > 0 ? <button className="btn" onClick={() => setPasso(passo - 1)}>Voltar</button> : <button className="btn" onClick={onFechar}>Cancelar</button>}
              {passo < 2 ? (
                <Button className="primary" onClick={avancar} disabled={!op} data-testid="pub-continuar">Continuar<ArrowRight className="ic arr" /></Button>
              ) : Object.keys(erros).filter((k) => erros[k]).length > 0 ? (
                <Button className="primary" onClick={voltarCorrigir} data-testid="pub-corrigir-campos">Voltar e corrigir</Button>
              ) : (
                <Button className="primary" carregando={publicar.isPending} onClick={() => publicar.mutate()} disabled={!previa.data} data-testid="pub-publicar">Publicar</Button>
              )}
            </footer>
          </>
        )}
      </div>
    </Drawer>
  );
}
