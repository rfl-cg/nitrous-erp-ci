import { useEffect, useId, useRef, useState } from "react";
import { msgFixa } from "../lib/erro";
import { chaveRecentes, conferirEscolhidos, esquecerEscolhido, lembrarEscolhido, type ConferirEscolhidos, type Recente } from "../lib/recentes";
import { useMe } from "../lib/session";
import { soSemelhantes, tituloSemelhantes } from "../lib/trechos";
import { PAUSA_DA_BUSCA } from "../lib/busca-atrasada";
import { useSugestoes } from "../lib/useSugestoes";
import { useModoUI } from "../shell/modo-ui";
import { CelulaProduto } from "./LinhaProduto";
import { ListaSugestoes, setaDaLista } from "./ListaSugestoes";
import { Microfone } from "./Microfone";
import { Sheet, useAriaDoCampo, useToast } from "./ui";
import "./busca-campo.css";

/** Campo com busca e lista suspensa (fornecedores, NCM, componentes). */
export function BuscaCampo<T>({
  buscar,
  render,
  onPick,
  placeholder,
  label,
  min = 1,
  exato,
  atraso = PAUSA_DA_BUSCA,
  botao,
  recentes,
  abrirCom,
}: {
  /** `sinal` cancela a consulta quando o texto muda. */
  buscar: (q: string, sinal?: AbortSignal) => Promise<T[]>;
  /** `q`: o texto que trouxe a opção, para destacar o trecho (`ui/Sugestao` `Destaque`). */
  render: (t: T, q: string) => React.ReactNode;
  onPick: (t: T) => void;
  placeholder?: string;
  label: string;
  min?: number;
  /** Código lido (leitor ou digitado + Enter): true para o item exato, que é adicionado na hora e deixa a folha aberta no toque. */
  exato?: (t: T, q: string) => boolean;
  /** Pausa da digitação (ms) antes de consultar. */
  atraso?: number;
  /** Só um botão (com este conteúdo) que abre a folha da busca, no toque e no computador: para ir ao lado de um campo que já existe
   *  (dentro de `.inbtn`). A busca só consulta com a folha aberta; com `min={0}` ela já abre com sugestões. */
  botao?: React.ReactNode;
  /**
   * Com o campo vazio, os últimos escolhidos por esta pessoa nesta loja (`lib/recentes`): só ids e nome ficam guardados.
   * `de` devolve `null` para o que não se lembra (a caixa lida pelo leitor); `conferir` busca o cadastro de hoje antes de mostrar.
   */
  recentes?: { tipo: string; titulo: string; de: (t: T) => Recente | null; conferir: ConferirEscolhidos; ignorar?: string };
  /** Abre a busca já com este texto (código lido pela câmera e não encontrado). Um objeto novo abre de novo. */
  abrirCom?: { texto: string } | null;
}) {
  const idLista = useId();
  const toast = useToast();
  const touch = useModoUI() !== "desktop";
  const ariaCampo = useAriaDoCampo({}); // A11Y-19: dentro de um `Field` com erro, o controle diz que está inválido
  const [q, setQ] = useState("");
  const [aberto, setAberto] = useState(false);
  const [ativo, setAtivo] = useState(0);
  // nos escolhidos recentemente nada vem marcado: Enter no campo vazio não escolhe por engano
  const [marcado, setMarcado] = useState(-1);
  const [conferidos, setConferidos] = useState<Recente[]>([]);
  // A busca da digitação que falhou já avisou: não repete a cada tecla enquanto a falha durar; a próxima busca que der certo rearma o aviso.
  const avisou = useRef(false);
  const confirmacao = useRef(0);
  const campo = useRef<HTMLInputElement>(null);
  // Desmontar invalida a escolha em voo.
  useEffect(() => () => { confirmacao.current++; }, []);
  // Fechar cancela a seleção pelo Enter; a consulta pode concluir para uma reabertura com o mesmo texto.
  const encerrar = () => { confirmacao.current++; setAberto(false); setMarcado(-1); };
  const mudarBusca = (valor: string) => {
    confirmacao.current++;
    if (valor.trim().length < min) avisou.current = false;
    setMarcado(-1);
    setQ(valor);
  };
  const ultima = useRef<{ q: string; lista: T[] }>({ q: "", lista: [] });
  const fechar = useRef<ReturnType<typeof setTimeout>>(undefined);
  const parado = botao !== undefined && !aberto;
  const { itens: lista, termo, buscando } = useSugestoes<T>(q, (t, sinal) => buscar(t, sinal), {
    parado,
    min,
    ms: atraso,
    aoResultado: (r, t) => {
      ultima.current = { q: t, lista: r };
      avisou.current = false;
      setAtivo(0);
    },
    aoErro: (e) => {
      // a lista parada pareceria «nada encontrado»: avisa uma vez por falha (mesmo molde do `confirmar`)
      if (avisou.current) return;
      avisou.current = true;
      toast(msgFixa(e, "Não foi possível buscar agora. Tente novamente."), "erro");
    },
  });
  const me = useMe().data;
  const chave = recentes && me ? chaveRecentes(recentes.tipo, me.user_id, me.loja_atual.id) : "";
  const mostraEscolhidos = !!chave && aberto && !q.trim() && min > 0;
  const config = useRef(recentes);
  useEffect(() => { config.current = recentes; });
  // confirma no servidor ao abrir; fechar (ou digitar) cancela e nada do que veio antes fica na tela
  useEffect(() => {
    if (!mostraEscolhidos) return;
    const controle = new AbortController();
    const { conferir, ignorar } = config.current!;
    void conferirEscolhidos(chave, conferir, controle.signal, ignorar).then((r) => { if (!controle.signal.aborted) setConferidos(r); });
    return () => { controle.abort(); setConferidos([]); };
  }, [mostraEscolhidos, chave]);
  const escolhidos = mostraEscolhidos ? conferidos : [];
  const semelhantes = lista.length > 0 && soSemelhantes(termo, lista) ? tituloSemelhantes(termo) : undefined;
  const escolher = (t: T, porCodigo = false) => {
    confirmacao.current++;
    const lembrar = chave ? recentes!.de(t) : null;
    if (lembrar) lembrarEscolhido(chave, lembrar);
    onPick(t);
    setQ("");
    setMarcado(-1);
    // leituras seguidas: no toque a folha continua aberta depois de adicionar por código
    if (!(touch && porCodigo)) setAberto(false);
  };
  /** Um escolhido recentemente é consultado de novo: valem a permissão, a situação e o preço de hoje. */
  const escolherRecente = async (r: Recente) => {
    const tentativa = ++confirmacao.current;
    try {
      const achados = await buscar(r.nome);
      if (tentativa !== confirmacao.current) return;
      const t = achados.find((x) => recentes!.de(x)?.id === r.id);
      if (t) return escolher(t);
      // a busca traz poucos: com muitos homônimos o escolhido fica de fora sem ter sumido, então o nome vai para o campo
      const [atual] = await recentes!.conferir([r], new AbortController().signal);
      if (tentativa !== confirmacao.current) return;
      if (atual !== null) return mudarBusca(r.nome);
      esquecerEscolhido(chave, r.id);
      setMarcado(-1);
      setConferidos((l) => l.filter((x) => x.id !== r.id));
      toast("Este cadastro não está mais disponível.", "erro");
    } catch (e) {
      toast(msgFixa(e, "Não foi possível buscar agora. Tente novamente."), "erro");
    }
  };
  const nomeRecente = (r: Recente) => (r.foto === undefined ? r.nome : <CelulaProduto foto={r.foto}>{r.nome}</CelulaProduto>);
  const porVoz = (texto: string) => {
    mudarBusca(texto);
    setAberto(true);
    campo.current?.focus();
  };
  useEffect(() => {
    if (!abrirCom) return;
    mudarBusca(abrirCom.texto);
    setAberto(true);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- só um novo pedido abre a busca; «mudarBusca» é recriada a cada render
  }, [abrirCom]);
  /** Enter com `exato` (leitor de código: digita e manda Enter, no toque ou com mouse): busca já (sem esperar a pausa da digitação) e adiciona o item do código; senão escolhe o destacado. */
  const confirmar = async () => {
    const tentativa = ++confirmacao.current;
    const termo = q.trim();
    if (exato && termo.length >= min) {
      const r = ultima.current.q === termo ? ultima.current.lista : await buscar(termo).catch((e) => {
        // o código lido não foi adicionado: sem o aviso, a leitura parece não ter feito nada
        toast(msgFixa(e, "Não foi possível buscar o código. Tente novamente."), "erro");
        return [] as T[];
      });
      if (tentativa !== confirmacao.current) return;
      const t = r.find((x) => exato(x, termo));
      if (t) return escolher(t, true);
    }
    if (aberto && escolhidos[marcado]) return void escolherRecente(escolhidos[marcado]);
    if (aberto && lista[ativo]) escolher(lista[ativo]);
  };
  const folha = (
    <Sheet open={aberto} onClose={encerrar} title={label}>
      <div className="busca-folha">
        <div className="busca-linha">
          <input ref={campo} autoFocus aria-label={label} placeholder={placeholder} value={q} inputMode="search" enterKeyHint="search" autoComplete="off"
            onChange={e => mudarBusca(e.target.value)} onKeyDown={e => { if (e.key === "Enter") { e.preventDefault(); void confirmar(); } }} />
          <Microfone aoTexto={porVoz} />
        </div>
        {escolhidos.length > 0 && <p className="busca-titulo">{recentes!.titulo}</p>}
        {semelhantes && <p className="busca-titulo" role="status">{semelhantes}</p>}
        <div role="listbox" aria-label={label}>
          {escolhidos.map((r) => <button type="button" role="option" key={r.id} onClick={() => void escolherRecente(r)}>{nomeRecente(r)}</button>)}
          {lista.map((t, i) => <button type="button" role="option" key={i} onClick={() => escolher(t)}>{render(t, termo)}</button>)}
        </div>
        {q.trim().length >= min && lista.length === 0 && <p role="status">{buscando ? "Buscando…" : "Nenhum resultado."}</p>}
      </div>
    </Sheet>
  );
  if (botao !== undefined) return <>
    <button type="button" className="btn" aria-label={label} title={label} aria-haspopup="dialog" aria-expanded={aberto} onClick={() => setAberto(true)}>{botao}</button>
    {folha}
  </>;
  if (touch) return <div className="sel-busca">
    <button type="button" className="busca-abrir" aria-label={label} aria-describedby={ariaCampo["aria-describedby"]} aria-haspopup="dialog" aria-expanded={aberto} onClick={() => setAberto(true)}>{placeholder || label}</button>
    {folha}
  </div>;
  const visiveis = escolhidos.length || lista.length;
  const destacado = escolhidos.length ? marcado : ativo;
  return (
    <div className="sel-busca">
      <input
        ref={campo}
        value={q}
        placeholder={placeholder}
        aria-label={label}
        {...ariaCampo}
        aria-autocomplete="list"
        aria-controls={aberto && visiveis > 0 ? idLista : undefined}
        aria-activedescendant={aberto && visiveis > 0 && destacado >= 0 ? `${idLista}-${destacado}` : undefined}
        onChange={(e) => (clearTimeout(fechar.current), mudarBusca(e.target.value), setAberto(true))}
        onFocus={() => (clearTimeout(fechar.current), setAberto(true))}
        onBlur={() => (fechar.current = setTimeout(encerrar, 150))}
        onClick={() => setAberto(true)}
        onKeyDown={(e) => {
          // depois do Esc, o clique e as setas reabrem a lista
          if (!aberto && (e.key === "ArrowDown" || e.key === "ArrowUp")) return (e.preventDefault(), setAberto(true));
          const seta = setaDaLista(e, destacado, visiveis);
          if (seta !== null) (escolhidos.length ? setMarcado : setAtivo)(seta);
          else if (e.key === "Enter" && (exato || (aberto && (escolhidos.length ? escolhidos[marcado] : lista[ativo])))) (e.preventDefault(), void confirmar());
        }}
      />
      <Microfone aoTexto={porVoz} />
      {aberto && escolhidos.length > 0 && <ListaSugestoes id={idLista} titulo={recentes!.titulo} itens={escolhidos} ativo={marcado} render={nomeRecente} onEscolher={(r) => void escolherRecente(r)} onFechar={encerrar} />}
      {aberto && !escolhidos.length && lista.length > 0 && <ListaSugestoes id={idLista} titulo={semelhantes} itens={lista} ativo={ativo} render={(t) => render(t, termo)} onEscolher={escolher} onFechar={encerrar} />}
    </div>
  );
}
