import { CalendarBlank, CaretLeft, CaretRight, Check, MagnifyingGlass } from "@phosphor-icons/react";
import { useEffect, useMemo, useState } from "react";
import { brl, digits } from "../../lib/format";
import { useMe } from "../../lib/session";
import { Sheet } from "../../ui/ui";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { hoje, somaDias } from "../vendas/comum";
import { useFormasCampo, useRegrasCampo } from "./regras";
import {
  DIAS_QUANDO,
  dataExtenso,
  favoritas,
  formasDoCampo,
  lerUsoFormas,
  maxParcelas,
  novoPagamento,
  pagamentoResumo,
  parcelasDe,
  prazoTexto,
  registrarUsoForma,
  type PagamentoCampo,
  type Quando,
} from "./passos";
import { avisoDoMaximoDeParcelas, formaAceitaPrazo } from "./pagamento-regras";
import { parseNum } from "../../lib/numeros";
import { radiosTeclado } from "../../ui/useAbasTeclado";
import { ComMicrofone } from "../../ui/Microfone";

type Vista = "principal" | "formas" | "parcelado";

const PRESETS: { q: Exclude<Quando, "parcelado" | "outra">; nome: string }[] = [
  { q: "avista", nome: "À vista" },
  { q: "dias15", nome: "Em 15 dias" },
  { q: "dias30", nome: "Em 30 dias" },
];

type Props = {
  aberto: boolean;
  onFechar: () => void;
  /** Total a pagar (já com o desconto geral): o parcelado divide este valor. */
  total: number;
  /** Pagamento atual do pedido; abrir e fechar sem confirmar não muda nada (L14). */
  atual?: PagamentoCampo;
  onConfirmar: (p: PagamentoCampo) => void;
};

/**
 * Pagamento em duas perguntas na mesma folha: «Como» (3 favoritas + «Outra forma») e «Quando» (À vista, Em 15 dias,
 * Em 30 dias, Parcelado e Outra data, cada um com a data pronta). O estado e a conta das parcelas são os do formulário de
 * Vendas (`cronograma`); a folha só escolhe. «Confirmar» é o único que marca o pagamento como confirmado.
 */
export function PagamentoSheet({ aberto, onFechar, total, atual, onConfirmar }: Props) {
  const { data: me } = useMe();
  const formas = useFormasCampo();
  // máximo de parcelas do vendedor (REG-01): só informa; acima dele o serviço pede o código de gerente
  const limite = useRegrasCampo().promos?.max_parcelas ?? null;
  const dono = me ? `${me.user_id}:${me.loja_atual.id}` : "";
  const [vista, setVista] = useState<Vista>("principal");
  const [p, setP] = useState<PagamentoCampo>(() => novoPagamento(hoje()));
  const [busca, setBusca] = useState("");
  const [usos, setUsos] = useState<Record<string, number>>({});
  const disponiveis = useMemo(() => formasDoCampo(formas.data), [formas.data]);
  const favs = useMemo(() => favoritas(disponiveis, usos), [disponiveis, usos]);

  // Ao abrir, volta ao que o pedido tinha (ou ao começo) com as datas contadas de hoje: fechar sem confirmar descarta tudo.
  useEffect(() => {
    if (!aberto) return;
    const h = hoje();
    const u = dono ? lerUsoFormas(dono) : {};
    setUsos(u);
    setVista("principal");
    setBusca("");
    setP({ ...(atual ?? novoPagamento(h)), base: h, confirmado: false });
    // eslint-disable-next-line react-hooks/exhaustive-deps -- reinicia só ao abrir; atual e dono não podem apagar o que a pessoa escolheu
  }, [aberto]);
  // Sem forma escolhida, a primeira favorita já vem marcada (precisa de «Confirmar» do mesmo jeito).
  useEffect(() => {
    if (aberto && !p.forma_id && favs[0]) setP((x) => (x.forma_id ? x : { ...x, forma_id: favs[0].id, forma_nome: favs[0].nome }));
  }, [aberto, favs, p.forma_id]);

  const forma = disponiveis.find((f) => f.id === p.forma_id);
  const teto = maxParcelas(forma);
  // CEL-05: prazo e parcelamento só no boleto e no cartão de crédito; o rascunho antigo com prazo noutra forma abre à vista
  const semPrazo = !!forma && !formaAceitaPrazo(forma.tipo);
  const escolhido: PagamentoCampo = semPrazo && p.quando !== "avista" ? { ...p, quando: "avista" } : p;
  const escolherForma = (id: string) => {
    const f = disponiveis.find((x) => x.id === id);
    if (!f) return;
    // trocar entre boleto e cartão não zera o prazo (L13); nas demais formas o pagamento volta a ser à vista
    const t = maxParcelas(f);
    setP((x) => ({ ...x, forma_id: f.id, forma_nome: f.nome, forma_tipo: f.tipo, ...(!formaAceitaPrazo(f.tipo) ? { quando: "avista" as const } : x.quando === "parcelado" ? { n: Math.min(x.n, t) } : {}) }));
    setVista("principal");
  };
  const hojeISO = hoje();
  const dataDe = (q: Quando) => somaDias(hojeISO, DIAS_QUANDO[q] ?? 0);
  const confirmar = () => {
    if (!p.forma_id) return;
    if (dono) registrarUsoForma(dono, p.forma_id);
    onConfirmar({ ...escolhido, forma_tipo: forma?.tipo ?? escolhido.forma_tipo, confirmado: true });
  };

  const titulo = vista === "formas" ? "Forma de pagamento do cliente" : vista === "parcelado" ? "Parcelado" : "Forma e prazo de pagamento";
  const voltar = vista !== "principal" ? (
    <button type="button" className="cp-voltar-sheet" onClick={() => setVista("principal")}>
      <CaretLeft className="ic" /> Voltar
    </button>
  ) : null;

  const confirmarBtn = (
    <button type="button" className="btn primary cp-cta-sheet" disabled={!p.forma_id} onClick={confirmar} data-testid="campo-pag-confirmar">
      Confirmar · {pagamentoResumo(escolhido)}
    </button>
  );

  const principal = (
    <div className="cp-pag">
      <h3 className="cp-lab">Forma de pagamento</h3>
      <div className="cp-favs" role="radiogroup" aria-label="Forma de pagamento" {...radiosTeclado()}>
        {[...favs, ...(forma && !favs.some((f) => f.id === forma.id) ? [forma] : [])].map((f) => (
          <button type="button" role="radio" aria-checked={p.forma_id === f.id} key={f.id} className="cp-fav" data-so-foco={(escolhido.quando !== "avista" && !formaAceitaPrazo(f.tipo)) || (escolhido.quando === "parcelado" && maxParcelas(f) < p.n) ? "" : undefined} onClick={() => escolherForma(f.id)} data-testid={`campo-pag-forma-${f.tipo}`}>
            {f.nome}
            {p.forma_id === f.id && <Check className="ic" />}
          </button>
        ))}
        {disponiveis.length > favs.length && (
          <button type="button" className="cp-fav mais" onClick={() => (setBusca(""), setVista("formas"))} data-testid="campo-pag-outra-forma">
            Outra forma <CaretRight className="ic" />
          </button>
        )}
      </div>
      {/* sem sinal e sem formas guardadas no aparelho (TD-ERRO-LISTAS-e): com elas guardadas a folha segue com elas, como hoje */}
      <ErroOpcoes q={formas} oque="as formas de pagamento" />
      <h3 className="cp-lab">Prazo de pagamento</h3>
      <div className="cp-quando" role="radiogroup" aria-label="Prazo de pagamento" {...radiosTeclado()}>
        {PRESETS.map(({ q, nome }) => (
          <button type="button" role="radio" aria-checked={escolhido.quando === q} key={q} className="cp-qd" disabled={semPrazo && q !== "avista"} onClick={() => setP({ ...p, quando: q })} data-testid={`campo-pag-quando-${q}`}>
            <span className="cp-rd" aria-hidden />
            <span className="cp-qd-t">
              <b>{nome}</b>
              <small>{q === "avista" ? `hoje, ${dataExtenso(hojeISO)}` : `vence em ${dataExtenso(dataDe(q))}`}</small>
            </span>
          </button>
        ))}
        <button
          type="button"
          role="radio"
          aria-checked={escolhido.quando === "parcelado"}
          className="cp-qd"
          disabled={semPrazo}
          data-so-foco // o clique abre a vista das parcelas: a seta só passa por ela
          onClick={() => (setP({ ...p, quando: "parcelado", n: Math.min(Math.max(p.n, 2), teto) }), setVista("parcelado"))}
          data-testid="campo-pag-quando-parcelado"
        >
          <span className="cp-rd" aria-hidden />
          <span className="cp-qd-t">
            <b>Parcelado</b>
            <small>{semPrazo ? "boleto ou cartão de crédito" : escolhido.quando === "parcelado" ? `${p.n}x · ${prazoTexto(escolhido)}` : `de 2 a ${teto} vezes`}</small>
          </span>
          <CaretRight className="ic" />
        </button>
        <button type="button" role="radio" aria-checked={escolhido.quando === "outra"} className="cp-qd" disabled={semPrazo} onClick={() => setP({ ...p, quando: "outra", data: p.data || hojeISO })} data-testid="campo-pag-quando-outra">
          <span className="cp-rd" aria-hidden />
          <span className="cp-qd-t">
            <b>Outra data…</b>
            <small>{escolhido.quando === "outra" && p.data ? `vence em ${dataExtenso(p.data)}` : "selecionar no calendário"}</small>
          </span>
          <CalendarBlank className="ic" />
        </button>
        {escolhido.quando === "outra" && (
          <input type="date" className="cp-data" min={hojeISO} value={p.data ?? ""} onChange={(e) => setP({ ...p, data: e.target.value && e.target.value >= hojeISO ? e.target.value : hojeISO })} aria-label="Data do vencimento" data-testid="campo-pag-data" />
        )}
      </div>
      {semPrazo && <p className="cp-nota-pz">Prazo e parcelamento somente no boleto e no cartão de crédito.</p>}
    </div>
  );

  const outras = disponiveis.filter((f) => !busca || f.nome.toLocaleLowerCase("pt-BR").includes(busca.toLocaleLowerCase("pt-BR")));
  const listaFormas = (
    <div className="cp-pag">
      <label className="cp-busca">
        <MagnifyingGlass className="ic" aria-hidden />
        <ComMicrofone aoTexto={setBusca}>
          <input value={busca} onChange={(e) => setBusca(e.target.value)} placeholder="Procurar forma de pagamento" aria-label="Procurar forma de pagamento" autoComplete="off" />
        </ComMicrofone>
      </label>
      <div role="listbox" aria-label="Formas de pagamento" className="cp-opts">
        {outras.map((f) => (
          <button type="button" role="option" aria-selected={p.forma_id === f.id} key={f.id} className="cp-opt" onClick={() => escolherForma(f.id)}>
            <span>{f.nome}</span>
            <small>{maxParcelas(f) > 1 ? `até ${maxParcelas(f)}x` : "1x"}</small>
          </button>
        ))}
        {outras.length === 0 && <p className="cp-vazio">Nenhuma forma com esse nome.</p>}
      </div>
    </div>
  );

  const nsLista = Array.from({ length: teto - 1 }, (_, i) => i + 2);
  const parcelas = parcelasDe({ ...p, quando: "parcelado" }, total, hojeISO);
  const parcelado = (
    <div className="cp-pag">
      <small className="cp-sub">{p.forma_nome} · {brl(total)}</small>
      <h3 className="cp-lab">Parcelas</h3>
      <div className="cp-chips" role="radiogroup" aria-label="Número de parcelas" aria-describedby={limite !== null ? "cp-pag-limite" : undefined} {...radiosTeclado()}>
        {nsLista.map((n) => (
          <button type="button" role="radio" aria-checked={p.n === n} key={n} className="cp-chip" onClick={() => setP({ ...p, quando: "parcelado", n })} data-testid={`campo-pag-parcelas-${n}`}>
            {n}x
          </button>
        ))}
      </div>
      {limite !== null && <p className="cp-nota-pz" id="cp-pag-limite" data-testid="campo-pag-limite">{avisoDoMaximoDeParcelas(limite, p.entrada)}</p>}
      <h3 className="cp-lab">Intervalo</h3>
      {/* com um intervalo digitado a seta só leva o foco, senão ele se perde (45 é o que «Outro» repõe) */}
      <div className="cp-seg" role="radiogroup" aria-label="Intervalo entre as parcelas" {...radiosTeclado(![15, 30, 45].includes(p.intervalo))}>
        {[15, 30].map((d) => (
          <button type="button" role="radio" aria-checked={p.intervalo === d} key={d} onClick={() => setP({ ...p, intervalo: d })}>
            {d} dias
          </button>
        ))}
        <button type="button" role="radio" aria-checked={![15, 30].includes(p.intervalo)} onClick={() => setP({ ...p, intervalo: 45 })}>
          Outro
        </button>
      </div>
      {![15, 30].includes(p.intervalo) && (
        <label className="cp-dias">
          Dias entre as parcelas
          <input inputMode="numeric" value={String(p.intervalo)} onChange={(e) => setP({ ...p, intervalo: Math.max(1, Math.min(365, Number(digits(e.target.value)) || 1)) })} aria-label="Dias entre as parcelas" />
        </label>
      )}
      <h3 className="cp-lab">Primeira parcela</h3>
      <div className="cp-quando" role="radiogroup" aria-label="Primeira parcela" {...radiosTeclado()}>
        <button type="button" role="radio" aria-checked={!p.entrada} className="cp-qd" onClick={() => setP({ ...p, entrada: false })}>
          <span className="cp-rd" aria-hidden />
          <span className="cp-qd-t"><b>Em {p.intervalo} dias</b><small>vence em {dataExtenso(somaDias(hojeISO, p.intervalo))}</small></span>
        </button>
        <button type="button" role="radio" aria-checked={p.entrada} className="cp-qd" onClick={() => setP({ ...p, entrada: true })}>
          <span className="cp-rd" aria-hidden />
          <span className="cp-qd-t"><b>Hoje (entrada)</b><small>{dataExtenso(hojeISO)}</small></span>
        </button>
      </div>
      <h3 className="cp-lab">Cronograma</h3>
      <ol className="cp-cron" data-testid="campo-pag-cronograma">
        {parcelas.map((x, i) => (
          <li key={i}>
            <span className="cp-cn">{i + 1}/{parcelas.length}</span>
            <span>{dataExtenso(x.vencimento, true)}</span>
            <b className="num">{brl(parseNum(x.valor))}</b>
          </li>
        ))}
      </ol>
      <p className="cp-nota-pz">Prazo automático: se o total for alterado, o sistema recalcula as datas e os valores. Para editar parcela por parcela, use o formulário completo.</p>
    </div>
  );

  return (
    <Sheet open={aberto} onClose={onFechar} title={titulo} footer={vista === "formas" ? voltar : <>{voltar}{confirmarBtn}</>}>
      <p className="cp-sub" aria-live="polite">Pedido de <b className="num">{brl(total)}</b></p>
      {vista === "principal" ? principal : vista === "formas" ? listaFormas : parcelado}
    </Sheet>
  );
}
