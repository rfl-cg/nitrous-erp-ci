import { useEffect, useId, useRef, useState } from "react";
import { msgFixa } from "../lib/erro";
import { useModoUI } from "../shell/modo-ui";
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
  atraso = 220,
  botao,
}: {
  buscar: (q: string) => Promise<T[]>;
  render: (t: T) => React.ReactNode;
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
}) {
  const idLista = useId();
  const toast = useToast();
  const touch = useModoUI() !== "desktop";
  const ariaCampo = useAriaDoCampo({}); // A11Y-19: dentro de um `Field` com erro, o controle diz que está inválido
  const [q, setQ] = useState("");
  const [lista, setLista] = useState<T[]>([]);
  const [aberto, setAberto] = useState(false);
  const [ativo, setAtivo] = useState(0);
  const [buscando, setBuscando] = useState(false);
  const seq = useRef(0);
  // A busca da digitação que falhou já avisou: não repete a cada tecla enquanto a falha durar; a próxima busca que der certo rearma o aviso.
  const avisou = useRef(false);
  const confirmacao = useRef(0);
  // Desmontar invalida a consulta em voo: a falha dela não avisa na tela para onde a pessoa já foi.
  useEffect(() => () => { confirmacao.current++; seq.current++; }, []);
  // Fechar cancela a seleção pelo Enter; a consulta pode concluir para uma reabertura com o mesmo texto.
  const encerrar = () => { confirmacao.current++; setAberto(false); };
  const mudarBusca = (valor: string) => { confirmacao.current++; setQ(valor); };
  const ultima = useRef<{ q: string; lista: T[] }>({ q: "", lista: [] });
  const fechar = useRef<ReturnType<typeof setTimeout>>(undefined);
  const parado = botao !== undefined && !aberto;
  useEffect(() => {
    const n = ++seq.current;
    if (parado || q.trim().length < min) {
      avisou.current = false;
      setLista([]);
      setBuscando(false);
      return;
    }
    setBuscando(true);
    // debounce:ok dispara a busca (buscar) com controle de corrida por `seq`, não guarda o texto atrasado
    const t = setTimeout(() => {
      buscar(q.trim())
        .then((r) => n === seq.current && ((ultima.current = { q: q.trim(), lista: r }), (avisou.current = false), setLista(r), setAtivo(0), setBuscando(false)))
        .catch((e: unknown) => {
          // melhor-esforço: a busca mais nova já substituiu esta
          if (n !== seq.current) return;
          setBuscando(false);
          // a lista parada pareceria «nada encontrado»: avisa uma vez por falha (mesmo molde do `confirmar`)
          if (avisou.current) return;
          avisou.current = true;
          toast(msgFixa(e, "Não foi possível buscar agora. Tente de novo."), "erro");
        });
    }, atraso);
    return () => clearTimeout(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- busca só quando muda o texto; buscar vem novo a cada render
  }, [q, parado]);
  const escolher = (t: T, porCodigo = false) => {
    confirmacao.current++;
    seq.current++;
    onPick(t);
    setQ("");
    setLista([]);
    setBuscando(false);
    // leituras seguidas: no toque a folha continua aberta depois de adicionar por código
    if (!(touch && porCodigo)) setAberto(false);
  };
  /** Enter com `exato` (leitor de código: digita e manda Enter, no toque ou com mouse): busca já (sem esperar a pausa da digitação) e adiciona o item do código; senão escolhe o destacado. */
  const confirmar = async () => {
    const tentativa = ++confirmacao.current;
    const termo = q.trim();
    if (exato && termo.length >= min) {
      const r = ultima.current.q === termo ? ultima.current.lista : await buscar(termo).catch((e) => {
        // o código lido não foi adicionado: sem o aviso, a leitura parece não ter feito nada
        toast(msgFixa(e, "Não foi possível buscar o código. Tente de novo."), "erro");
        return [] as T[];
      });
      if (tentativa !== confirmacao.current) return;
      const t = r.find((x) => exato(x, termo));
      if (t) return escolher(t, true);
    }
    if (lista[ativo]) escolher(lista[ativo]);
  };
  const folha = (
    <Sheet open={aberto} onClose={encerrar} title={label}>
      <div className="busca-folha">
        <input autoFocus aria-label={label} placeholder={placeholder} value={q} inputMode="search" enterKeyHint="search" autoComplete="off"
          onChange={e => mudarBusca(e.target.value)} onKeyDown={e => { if (e.key === "Enter") { e.preventDefault(); void confirmar(); } }} />
        <div role="listbox" aria-label={label}>{lista.map((t, i) => <button type="button" role="option" key={i} onClick={() => escolher(t)}>{render(t)}</button>)}</div>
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
  return (
    <div className="sel-busca">
      <input
        value={q}
        placeholder={placeholder}
        aria-label={label}
        {...ariaCampo}
        aria-autocomplete="list"
        aria-controls={aberto && lista.length > 0 ? idLista : undefined}
        aria-activedescendant={aberto && lista.length > 0 ? `${idLista}-${ativo}` : undefined}
        onChange={(e) => (clearTimeout(fechar.current), mudarBusca(e.target.value), setAberto(true))}
        onFocus={() => (clearTimeout(fechar.current), setAberto(true))}
        onBlur={() => (fechar.current = setTimeout(encerrar, 150))}
        onKeyDown={(e) => {
          if (e.key === "ArrowDown") (e.preventDefault(), setAtivo((a) => Math.min(a + 1, lista.length - 1)));
          else if (e.key === "ArrowUp") (e.preventDefault(), setAtivo((a) => Math.max(a - 1, 0)));
          else if (e.key === "Enter" && (exato || lista[ativo])) (e.preventDefault(), void confirmar());
        }}
      />
      {aberto && lista.length > 0 && (
        <div className="lista" role="listbox" id={idLista}>
          {lista.map((t, i) => (
            <button type="button" key={i} id={`${idLista}-${i}`} className={i === ativo ? "on" : ""} onMouseDown={(e) => (e.preventDefault(), escolher(t))} role="option" aria-selected={i === ativo}>
              {render(t)}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
