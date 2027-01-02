// Lista suspensa longa (sugestoes-63): com mais de dez opções vira campo de busca; com até dez é o `<select>` de sempre. O valor
// enviado, os rótulos e a ordem são os mesmos. No computador a pessoa digita no próprio campo; no toque abre uma folha, sem
// abrir o teclado por conta própria. Setas e Enter escolhem, Esc fecha e o Tab nunca troca o valor.
import { CaretDown } from "@phosphor-icons/react";
import { useContext, useEffect, useId, useRef, useState, type SelectHTMLAttributes } from "react";
import { escolheuEm } from "../lib/digitado";
import { contemPalavras, MUITAS_OPCOES } from "../lib/trechos";
import { useModoUI } from "../shell/modo-ui";
import { CampoContexto, useAriaDeCampoComBotao } from "./campo-contexto";
import { ListaSugestoes, setaDaLista } from "./ListaSugestoes";
import { Microfone } from "./Microfone";
import { Sheet } from "./Sheet";
import { Destaque } from "./Sugestao";
import { Select } from "./ui";
import "./busca-campo.css";
import "./select-busca.css";

type Opcao = { value: string; label: string };
type Props = Omit<SelectHTMLAttributes<HTMLSelectElement>, "onChange" | "value"> & {
  options: Opcao[];
  /** A opção de valor vazio («Todos», «Escolha»), como no `Select`. */
  placeholder?: string;
  value?: string;
  onChange: (e: { target: { value: string } }) => void;
};

export function SelectBusca(props: Props) {
  return props.options.length > MUITAS_OPCOES ? <Longa {...props} /> : <Select {...props} />;
}

function Longa({ options, placeholder, value = "", onChange, disabled, "aria-label": rotulo, "aria-labelledby": rotuladoPor, style, ...resto }: Props) {
  const touch = useModoUI() !== "desktop";
  const idLista = useId();
  const idValor = useId();
  const idRotulo = useContext(CampoContexto)?.idRotulo;
  const aria = useAriaDeCampoComBotao({ "aria-label": rotulo, "aria-labelledby": rotuladoPor, "aria-describedby": resto["aria-describedby"], "aria-invalid": resto["aria-invalid"] });
  const [aberto, setAberto] = useState(false);
  /** `null`: nada digitado, o campo mostra a opção escolhida. */
  const [q, setQ] = useState<string | null>(null);
  const [ativo, setAtivo] = useState(0);
  const [titulo, setTitulo] = useState("");
  const moldura = useRef<HTMLSpanElement>(null);
  const fechar = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(fechar.current), []);

  const todas = placeholder !== undefined ? [{ value: "", label: placeholder }, ...options] : options;
  const escolhida = todas.find((o) => o.value === value)?.label ?? "";
  const filtradas = q ? todas.filter((o) => contemPalavras(o.label, q)) : todas;
  const destacada = Math.min(ativo, filtradas.length - 1);

  const encerrar = () => {
    clearTimeout(fechar.current);
    setAberto(false);
    setQ(null);
  };
  const abrir = () => {
    clearTimeout(fechar.current);
    if (aberto) return;
    setAtivo(Math.max(0, todas.findIndex((o) => o.value === value)));
    setTitulo(rotulo ?? (idRotulo ? document.getElementById(idRotulo)?.textContent : null) ?? "Opções");
    setAberto(true);
  };
  const escolher = (o: Opcao) => {
    encerrar();
    if (o.value === value) return;
    onChange({ target: { value: o.value } });
    if (moldura.current) escolheuEm(moldura.current);
  };
  const desenho = (o: Opcao) => <span className="sel-op" data-valor={o.value}><Destaque texto={o.label} q={q ?? ""} /></span>;
  const vazio = <p className="sel-vazio" role="status">Nenhuma opção com esse texto.</p>;

  if (touch) {
    return (
      <span ref={moldura} className="sel-longa" style={style}>
        <button
          type="button"
          role="combobox"
          data-valor={value}
          {...(resto as object)}
          {...aria}
          className={`sel-longa-abrir ${resto.className ?? ""}`}
          disabled={disabled}
          aria-label={rotulo}
          aria-labelledby={rotuladoPor ?? (!rotulo && idRotulo ? `${idRotulo} ${idValor}` : undefined)}
          aria-describedby={rotulo ? idValor : aria["aria-describedby"]}
          aria-haspopup="dialog"
          aria-expanded={aberto}
          onClick={abrir}
        >
          <span id={idValor}>{escolhida}</span>
        </button>
        <CaretDown className="ic" aria-hidden="true" />
        <Sheet open={aberto} onClose={encerrar} title={titulo}>
          <div className="busca-folha">
            <div className="busca-linha">
              <input aria-label={`Buscar em ${titulo}`} placeholder="Buscar opção" value={q ?? ""} inputMode="search" enterKeyHint="search" autoComplete="off"
                onChange={(e) => setQ(e.target.value)} onKeyDown={(e) => { if (e.key === "Enter") { e.preventDefault(); if (filtradas.length === 1) escolher(filtradas[0]); } }} />
              <Microfone aoTexto={setQ} />
            </div>
            <div role="listbox" aria-label={titulo}>
              {filtradas.map((o) => <button type="button" role="option" key={o.value} aria-selected={o.value === value} onClick={() => escolher(o)}>{desenho(o)}</button>)}
            </div>
            {!filtradas.length && vazio}
          </div>
        </Sheet>
      </span>
    );
  }
  const visivel = aberto && filtradas.length > 0;
  return (
    <span ref={moldura} className="sel-longa" style={style}>
      <input
        {...(resto as object)}
        {...aria}
        role="combobox"
        data-valor={value}
        aria-label={rotulo}
        aria-expanded={aberto}
        aria-autocomplete="list"
        aria-controls={visivel ? idLista : undefined}
        aria-activedescendant={visivel ? `${idLista}-${destacada}` : undefined}
        autoComplete="off"
        disabled={disabled}
        title={escolhida}
        value={q ?? escolhida}
        // `mousedown`, e não `click`: o clique no título do campo só dá o foco, como num `<select>`
        onMouseDown={(e) => {
          if (disabled || e.button !== 0) return;
          e.preventDefault();
          e.currentTarget.focus();
          e.currentTarget.select();
          abrir();
        }}
        onFocus={(e) => { clearTimeout(fechar.current); e.currentTarget.select(); }}
        onBlur={() => (fechar.current = setTimeout(encerrar, 150))}
        onChange={(e) => {
          abrir();
          setQ(e.target.value);
          setAtivo(0);
        }}
        onKeyDown={(e) => {
          if (!aberto) {
            // como num `<select>`, o Enter não envia o formulário
            if (e.key === "Enter") e.preventDefault();
            if (e.key === "ArrowDown" || e.key === "ArrowUp") (e.preventDefault(), abrir());
            return;
          }
          const seta = setaDaLista(e, destacada, filtradas.length);
          if (seta !== null) return setAtivo(seta);
          if (e.key === "Enter") {
            e.preventDefault();
            if (filtradas[destacada]) escolher(filtradas[destacada]);
          }
        }}
      />
      <CaretDown className="ic" aria-hidden="true" />
      {aberto && <ListaSugestoes id={idLista} rotulo={titulo} itens={filtradas} ativo={destacada} render={desenho} onEscolher={escolher} onFechar={encerrar} foraDoTab vazio={vazio} />}
    </span>
  );
}
