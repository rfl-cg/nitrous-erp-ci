// «Parcelas e vencimentos» (CEL-05): quantidade, intervalo, primeiro vencimento, data e valor de cada parcela e entrada com
// valor e forma próprios. As contas são as de `pagamento-regras` e nada vale antes de «Confirmar parcelas».
import { Minus, Plus } from "@phosphor-icons/react";
import { useEffect, useRef, useState } from "react";
import { somaDias } from "../../../lib/datas";
import { brl, digits } from "../../../lib/format";
import { n2, parseNum } from "../../../lib/numeros";
import { Folha } from "../../../ui/celular/Folha";
import { useToast } from "../../../ui/ui";
import { radiosTeclado } from "../../../ui/useAbasTeclado";
import {
  ajustarValor,
  diasEntre,
  dividirIgualmente,
  entradaSugerida,
  faltaNoPlano,
  intervaloDoPlano,
  MAX_DIAS_PLANO,
  MAX_PARCELAS_PLANO,
  planoIgual,
  temAjuste,
  valoresDoPlano,
  type PlanoPagamento,
} from "../pagamento-regras";
import { useRegrasCampo } from "../regras";

export type FormaDeEntrada = { id: string; nome: string; tipo: string };

type Props = {
  aberta: boolean;
  titulo: string;
  plano: PlanoPagamento;
  total: number;
  /** Data do pagamento (hoje): os dias de cada parcela contam a partir dela. */
  base: string;
  /** Cartão: as parcelas não têm data de vencimento. */
  semDatas: boolean;
  /** Pix, dinheiro e cartão: as formas da entrada. */
  formasEntrada: FormaDeEntrada[];
  onFechar: () => void;
  onConfirmar: (p: PlanoPagamento) => void;
};

/** Campo de valor em reais: escreve o que a pessoa digita e só aplica ao sair ou no «Enter». */
function CampoValor({ valor, rotulo, somenteLeitura, onDigitar, testid }: { valor: number; rotulo: string; somenteLeitura?: boolean; onDigitar: (v: number) => void; testid?: string }) {
  const [texto, setTexto] = useState<string | null>(null);
  const aplicar = () => {
    if (texto === null) return;
    const v = parseNum(texto);
    setTexto(null);
    if (Number.isFinite(v) && Math.abs(v - valor) >= 0.005) onDigitar(v);
  };
  return (
    <label className="cc-valor">
      <span aria-hidden>R$</span>
      <input
        inputMode="decimal"
        enterKeyHint="done"
        autoComplete="off"
        aria-label={rotulo}
        readOnly={somenteLeitura}
        value={texto ?? n2(valor)}
        data-testid={testid}
        onFocus={(e) => {
          if (somenteLeitura) return;
          setTexto(n2(valor));
          const el = e.currentTarget;
          requestAnimationFrame(() => el.select());
        }}
        onChange={(e) => setTexto(e.target.value.replace(/[^\d,]/g, ""))}
        onBlur={aplicar}
        onKeyDown={(e) => e.key === "Enter" && e.currentTarget.blur()}
      />
    </label>
  );
}

/**
 * Número inteiro (parcelas, dias): o texto é o que a pessoa digita, e pode ficar vazio enquanto ela redigita. Seleciona ao
 * focar e aplica a cada número válido, para o botão «Confirmar» nunca ler um valor atrasado.
 */
function CampoInteiro({ valor, maximo, aoMudar, testid, rotuladoPor }: { valor: number; maximo: number; aoMudar: (v: number) => void; testid: string; rotuladoPor?: string }) {
  const [texto, setTexto] = useState<string | null>(null);
  return (
    <input
      inputMode="numeric"
      enterKeyHint="done"
      autoComplete="off"
      aria-labelledby={rotuladoPor}
      value={texto ?? String(valor)}
      data-testid={testid}
      onFocus={(e) => {
        const el = e.currentTarget;
        requestAnimationFrame(() => el.select());
      }}
      onChange={(e) => {
        const digitado = digits(e.target.value);
        const v = Math.min(maximo, Number(digitado));
        setTexto(v >= 1 ? String(v) : digitado);
        if (v >= 1) aoMudar(v);
      }}
      onBlur={() => setTexto(null)}
      onKeyDown={(e) => e.key === "Enter" && e.currentTarget.blur()}
    />
  );
}

export default function ParcelasFolha({ aberta, titulo, plano: inicial, total, base, semDatas, formasEntrada, onFechar, onConfirmar }: Props) {
  const toast = useToast();
  const [plano, setPlano] = useState(inicial);
  // o intervalo escolhido; uma parcela só não tem intervalo, e digitar «12» passa por «1» sem perdê-lo
  const passo = useRef(intervaloDoPlano(inicial));
  // abrir de novo parte do que o pedido tem: fechar sem confirmar não muda nada
  useEffect(() => {
    if (!aberta) return;
    passo.current = intervaloDoPlano(inicial);
    setPlano(inicial);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- reinicia só ao abrir
  }, [aberta]);

  // o máximo do vendedor (REG-01) conta a entrada; o servidor confere de novo no envio
  const limite = useRegrasCampo().promos?.max_parcelas ?? null;
  const n = plano.parcelas.length;
  const maximo = limite ? Math.max(1, Math.min(MAX_PARCELAS_PLANO, limite - (plano.entrada ? 1 : 0))) : MAX_PARCELAS_PLANO;
  const acima = !!limite && n + (plano.entrada ? 1 : 0) > limite;
  if (n > 1) passo.current = intervaloDoPlano(plano);
  const intervalo = passo.current;
  const primeiro = plano.parcelas[0]?.dias ?? 30;
  const entrada = plano.entrada;
  const valores = valoresDoPlano(plano, total);
  const falta = faltaNoPlano(plano, total);
  const refazer = (qtd: number, dias: number) => setPlano(planoIgual(Math.min(qtd, maximo), dias, passo.current, entrada));
  const comEntrada = (liga: boolean) => {
    const forma = formasEntrada.find((f) => f.tipo === "pix") ?? formasEntrada[0];
    const parcelas = dividirIgualmente(plano).parcelas;
    // com a entrada, o total não passa do máximo do vendedor
    setPlano({ parcelas: liga && limite ? parcelas.slice(0, Math.max(1, limite - 1)) : parcelas, entrada: liga && forma ? { valor: entradaSugerida(total), forma_id: forma.id, forma_nome: forma.nome } : undefined });
  };
  const mudarValor = (i: number, v: number) => {
    const novo = ajustarValor(plano, total, i, v);
    if (novo) setPlano(novo);
    else toast("O valor passa do total do pedido", "erro");
  };

  return (
    <Folha
      aberta={aberta}
      titulo={titulo}
      onFechar={onFechar}
      rodape={
        <div className="cc-folha-pe">
          <p className="cel-rodape-resumo">
            <span>{entrada ? "Entrada e parcelas" : "Soma das parcelas"}</span>
            <strong data-testid="campo-parcelas-soma">{brl(valores.reduce((t, v) => t + v, entrada?.valor ?? 0))}</strong>
          </p>
          <button type="button" className="btn cel-bt primary alto" disabled={!!falta || acima} onClick={() => onConfirmar(plano)} data-testid="campo-parcelas-confirmar">
            {acima ? "Reduza as parcelas" : falta === "entrada" ? "Revise a entrada" : falta === "parcelas" ? "Revise as parcelas" : "Confirmar parcelas"}
          </button>
        </div>
      }
    >
      <div className="cc-parcelas" data-testid="campo-parcelas">
        <div className="cc-campo">
          <span id="cc-qtd-rotulo">Número de parcelas</span>
          <div className="cc-passo" role="group" aria-labelledby="cc-qtd-rotulo">
            <button type="button" aria-label="Menos uma parcela" disabled={n <= 1} onClick={() => refazer(n - 1, primeiro)}><Minus className="ic" /></button>
            <CampoInteiro rotuladoPor="cc-qtd-rotulo" valor={n} maximo={maximo} testid="campo-parcelas-qtd" aoMudar={(v) => refazer(v, primeiro)} />
            <button type="button" aria-label="Mais uma parcela" disabled={n >= maximo} onClick={() => refazer(n + 1, primeiro)}><Plus className="ic" /></button>
          </div>
          {limite !== null && <small className="cp-nota" data-testid="campo-parcelas-limite">Seu máximo é de {limite} {limite === 1 ? "parcela" : "parcelas"}{entrada ? ", contando a entrada" : ""}.</small>}
        </div>
        {!semDatas && (
          <>
            <label className="cc-campo">
              <span>Dias entre as parcelas</span>
              <CampoInteiro valor={intervalo} maximo={MAX_DIAS_PLANO} testid="campo-parcelas-intervalo" aoMudar={(v) => {
                passo.current = v;
                refazer(n, primeiro);
              }} />
            </label>
            <label className="cc-campo">
              <span>Primeiro vencimento</span>
              <input type="date" min={base} max={somaDias(base, 1800)} value={somaDias(base, primeiro)} data-testid="campo-parcelas-primeiro" onChange={(e) => {
                if (e.target.value >= base) refazer(n, diasEntre(base, e.target.value));
              }} />
            </label>
          </>
        )}
        {formasEntrada.length > 0 && (limite !== 1 || !!entrada) && (
          <label className="cc-troca">
            <span>Receber entrada hoje</span>
            <input type="checkbox" role="switch" checked={!!entrada} onChange={(e) => comEntrada(e.target.checked)} data-testid="campo-parcelas-entrada" />
          </label>
        )}
        {entrada && (
          <div className="cc-entrada">
            <div className="cc-campo">
              <span>Valor da entrada</span>
              <CampoValor valor={entrada.valor} rotulo="Valor da entrada" testid="campo-parcelas-entrada-valor" onDigitar={(v) => setPlano({ parcelas: dividirIgualmente(plano).parcelas, entrada: { ...entrada, valor: v } })} />
            </div>
            <div className="cp-chips" role="radiogroup" aria-label="Forma da entrada" {...radiosTeclado()}>
              {formasEntrada.map((f) => (
                <button type="button" role="radio" aria-checked={entrada.forma_id === f.id} key={f.id} className={`cp-chip ${entrada.forma_id === f.id ? "on" : ""}`} onClick={() => setPlano({ ...plano, entrada: { ...entrada, forma_id: f.id, forma_nome: f.nome } })}>
                  {f.nome}
                </button>
              ))}
            </div>
          </div>
        )}
        <ol className="cc-cron" data-testid="campo-pag-cronograma">
          {plano.parcelas.map((p, i) => (
            <li key={i}>
              <b>Parcela {i + 1}</b>
              {!semDatas && (
                <input type="date" aria-label={`Vencimento da parcela ${i + 1}`} min={base} max={somaDias(base, 1800)} value={somaDias(base, p.dias)} onChange={(e) => {
                  if (e.target.value < base) return;
                  setPlano({ ...plano, parcelas: plano.parcelas.map((x, k) => (k === i ? { ...x, dias: diasEntre(base, e.target.value) } : x)) });
                }} />
              )}
              <CampoValor valor={valores[i]} rotulo={`Valor da parcela ${i + 1}`} somenteLeitura={n < 2} onDigitar={(v) => mudarValor(i, v)} testid="campo-parcela-valor" />
            </li>
          ))}
        </ol>
        {temAjuste(plano) && (
          <button type="button" className="btn" onClick={() => setPlano(dividirIgualmente(plano))} data-testid="campo-parcelas-dividir">Dividir igualmente</button>
        )}
      </div>
    </Folha>
  );
}
