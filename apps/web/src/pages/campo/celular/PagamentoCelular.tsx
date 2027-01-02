// Condições de pagamento do novo pedido no celular (CEL-05): forma de pagamento sem marca de início, prazo pronto num toque
// no boleto e no cartão de crédito e «Parcelas e vencimentos» para acertar parcela por parcela. O que se escolhe aqui vale na hora.
import { CaretRight, Check, MagnifyingGlass, Warning } from "@phosphor-icons/react";
import { lazy, Suspense, useState } from "react";
import { fmtDiaISO, hojeISO } from "../../../lib/datas";
import { brl } from "../../../lib/format";
import { useRede } from "../../../lib/offline/rede";
import { useMe } from "../../../lib/session";
import { parseNum } from "../../../lib/numeros";
import { Folha } from "../../../ui/celular/Folha";
import { ErroOpcoes } from "../../../ui/ErroCarregar";
import { ComMicrofone } from "../../../ui/Microfone";
import { radiosTeclado } from "../../../ui/useAbasTeclado";
import { simularCondicao } from "../../financeiro/condicoes";
import { rascunhoAgora, useCarrinho } from "../carrinho";
import { avisoDoMaximoDeParcelas, diasEntre, formaAceitaPrazo, mesmoPlano, planoDasParcelas, planoIgual, prazosProntos, temAjuste, type PlanoPagamento, type PrazoPronto } from "../pagamento-regras";
import { favoritas, formasDoCampo, lerUsoFormas, novoPagamento, parcelasDe, prazoTexto, type PagamentoCampo } from "../passos";
import { useCondicoesCampo, useFormasCampo, useRegrasCampo } from "../regras";

const ParcelasFolha = lazy(() => import("./ParcelasFolha"));

/** «Boleto bancário em 30 e 60 dias», «Pix à vista»: o texto da condição no rodapé e na revisão. */
export const textoDaCondicao = (p: PagamentoCampo) => `${p.forma_nome} ${p.quando === "avista" ? "à vista" : prazoTexto(p)}`;

const CARTAO = [1, 2, 3, 4];

/** Rascunho de antes da regra: prazo numa forma que só recebe à vista. O serviço recusaria o pedido. */
export function usePrazoIndevido() {
  const c = useCarrinho();
  // erro-silencioso: quem avisa a falha das formas é a própria etapa de pagamento; sem a lista, vale o tipo guardado no pedido
  const formas = useFormasCampo();
  const pag = c.pagamento?.confirmado ? c.pagamento : undefined;
  if (!pag || pag.quando === "avista") return false;
  const tipo = formasDoCampo(formas.data).find((f) => f.id === pag.forma_id)?.tipo ?? pag.forma_tipo;
  const hoje = hojeISO();
  return !!tipo && !formaAceitaPrazo(tipo) && parcelasDe(pag, c.totalFinal, hoje).some((x) => x.vencimento > hoje);
}

export function PagamentoCelular() {
  const c = useCarrinho();
  const { data: me } = useMe();
  const online = useRede().online;
  const formas = useFormasCampo();
  const condicoes = useCondicoesCampo();
  const limite = useRegrasCampo().promos?.max_parcelas ?? null;
  const [outras, setOutras] = useState(false);
  const [busca, setBusca] = useState("");
  const [parcelas, setParcelas] = useState<"nunca" | "aberta" | "fechada">("nunca");
  const hoje = hojeISO();
  const usos = me ? lerUsoFormas(`${me.user_id}:${me.loja_atual.id}`) : {};
  const disponiveis = formasDoCampo(formas.data);
  const favs = favoritas(disponiveis, usos, 4);
  const pag = c.pagamento?.confirmado ? c.pagamento : undefined;
  const forma = disponiveis.find((f) => f.id === pag?.forma_id);
  const tipo = forma?.tipo ?? pag?.forma_tipo;
  const comPrazo = !!pag && formaAceitaPrazo(tipo);
  const boleto = tipo === "boleto";
  const indevido = usePrazoIndevido();
  const prontos = prazosProntos(condicoes.data, hoje);
  const total = c.totalFinal;

  const gravar = (p: PagamentoCampo) => c.definirPagamento(p);
  const aPrazo = (p: PagamentoCampo, plano: PlanoPagamento) => {
    const escrito: PagamentoCampo = { ...p, quando: "plano", base: hoje, plano };
    gravar(escrito);
    return escrito;
  };
  const escolherForma = (id: string) => {
    const f = disponiveis.find((x) => x.id === id);
    setOutras(false);
    if (!f || pag?.forma_id === f.id) return;
    const novo: PagamentoCampo = { ...novoPagamento(hoje), forma_id: f.id, forma_nome: f.nome, forma_tipo: f.tipo, confirmado: true };
    if (f.tipo === "boleto") aplicarPrazo(novo, prontos[0]);
    else if (f.tipo === "cartao_credito") aPrazo(novo, planoIgual(1, 30, 30));
    else gravar(novo);
  };
  /** A condição cadastrada leva os vencimentos que o sistema calcula (dia útil); sem sinal, os do aparelho. */
  const aplicarPrazo = (p: PagamentoCampo, prazo: PrazoPronto) => {
    const plano = { ...prazo.plano, prazo: prazo.chave };
    const escrito = aPrazo(p, plano);
    const condicao = condicoes.data?.find((x) => x.id === prazo.chave);
    if (!condicao || !online || !(total > 0)) return;
    void simularCondicao(condicao.id, total.toFixed(2), hoje).then(
      ({ parcelas: datas }) => {
        // a resposta atrasada não desfaz o que veio depois: outra forma, outro prazo, parcelas acertadas ou outro pedido
        if (rascunhoAgora()?.pagamento !== escrito) return;
        aPrazo(p, { ...plano, parcelas: plano.parcelas.map((x, i) => ({ ...x, dias: datas[i] ? Math.max(0, diasEntre(hoje, datas[i].vencimento)) : x.dias })) });
      },
      () => undefined, // erro-silencioso: sem a simulação ficam as datas calculadas no aparelho
    );
  };
  const avista = !pag || pag.quando === "avista";
  const lista = pag ? parcelasDe(pag, total, hoje) : [];
  const plano = pag?.quando === "plano" && pag.plano ? pag.plano : pag && !avista ? planoDasParcelas(lista.map((x) => ({ vencimento: x.vencimento, valor: parseNum(x.valor) })), hoje, total) : planoIgual(1, boleto ? 30 : 0, 30);
  const entradaFormas = disponiveis.filter((f) => f.tipo === "pix" || f.tipo === "dinheiro" || f.tipo === "cartao_credito" || f.tipo === "cartao_debito").map((f) => ({ id: f.id, nome: f.nome, tipo: f.tipo }));
  const achadas = disponiveis.filter((f) => !busca || f.nome.toLocaleLowerCase("pt-BR").includes(busca.toLocaleLowerCase("pt-BR")));
  const extra = forma && !favs.some((f) => f.id === forma.id) ? [forma] : [];

  return (
    <>
      <h2 className="cp-lab">Forma de pagamento</h2>
      <div className="cc-formas" role="radiogroup" aria-label="Forma de pagamento" data-testid="campo-pag-formas" {...radiosTeclado()}>
        {[...favs, ...extra].map((f) => (
          <button type="button" role="radio" aria-checked={pag?.forma_id === f.id} key={f.id} className="cc-forma" onClick={() => escolherForma(f.id)} data-testid={`campo-pag-forma-${f.tipo}`}>
            <span>{f.nome}</span>
            {pag?.forma_id === f.id && <Check className="ic" />}
          </button>
        ))}
      </div>
      {disponiveis.length > favs.length && (
        <button type="button" className="cc-alterar" onClick={() => (setBusca(""), setOutras(true))} data-testid="campo-pag-outra-forma">
          Outra forma de pagamento <CaretRight className="ic" />
        </button>
      )}
      <ErroOpcoes q={formas} oque="as formas de pagamento" />
      <ErroOpcoes q={condicoes} oque="as condições de pagamento" />

      {pag && !comPrazo && !indevido && (
        <p className="cc-avista" data-testid="campo-pag-avista"><span>À vista</span><b>Hoje, {fmtDiaISO(hoje)}</b></p>
      )}
      {pag && indevido && (
        <section className="cp-pts" aria-label="Prazo não permitido nesta forma de pagamento" data-testid="campo-pag-prazo-indevido">
          <h2><Warning className="ic" />Prazo não permitido nesta forma de pagamento</h2>
          <ul><li>Prazo e parcelamento somente no boleto e no cartão de crédito.</li></ul>
          <button type="button" className="btn" onClick={() => gravar({ ...pag, quando: "avista", base: hoje, data: undefined, plano: undefined })} data-testid="campo-pag-a-vista">Alterar para à vista</button>
        </section>
      )}
      {comPrazo && (
        <>
          <h2 className="cp-lab">{boleto ? "Vencimento" : "Número de parcelas"}</h2>
          <div className="cc-prazos" role="radiogroup" aria-label={boleto ? "Vencimento" : "Número de parcelas"} aria-describedby={limite !== null ? "cc-pag-limite" : undefined} {...radiosTeclado(!!pag.plano && temAjuste(pag.plano))}>
            {boleto ? (
              <>
                <button type="button" role="radio" aria-checked={avista} className="cp-chip" onClick={() => gravar({ ...pag, quando: "avista", base: hoje, plano: undefined })} data-testid="campo-pag-prazo">À vista</button>
                {prontos.map((p) => (
                  <button type="button" role="radio" aria-checked={!avista && mesmoPlano(pag.plano, p.plano, p.chave)} key={p.chave} className="cp-chip" onClick={() => aplicarPrazo(pag, p)} data-testid="campo-pag-prazo">{p.nome}</button>
                ))}
              </>
            ) : (
              CARTAO.map((n) => (
                <button type="button" role="radio" aria-checked={!avista && mesmoPlano(pag.plano, planoIgual(n, 30, 30))} key={n} className="cp-chip" onClick={() => aPrazo(pag, planoIgual(n, 30, 30))} data-testid={`campo-pag-parcelas-${n}`}>
                  {n} {n === 1 ? "parcela" : "parcelas"}
                </button>
              ))
            )}
          </div>
          {limite !== null && <p className="cp-nota" id="cc-pag-limite" data-testid="campo-pag-limite">{avisoDoMaximoDeParcelas(limite, !!plano.entrada)}</p>}
          {!avista && (
            <ul className="cc-resumo-parcelas" aria-label="Parcelas" data-testid="campo-pag-resumo">
              {lista.map((x, i) => (
                <li key={i}>
                  <span>{plano.entrada && i === 0 ? "Entrada" : `Parcela ${plano.entrada ? i : i + 1}`}{boleto || (plano.entrada && i === 0) ? ` · ${fmtDiaISO(x.vencimento)}` : ""}</span>
                  <b className="num">{brl(parseNum(x.valor))}</b>
                </li>
              ))}
            </ul>
          )}
          <button type="button" className="cc-alterar" onClick={() => setParcelas("aberta")} data-testid="campo-pag-alterar">
            {boleto ? "Alterar parcelas e vencimentos" : "Alterar parcelas"} <CaretRight className="ic" />
          </button>
        </>
      )}

      <Folha aberta={outras} titulo="Forma de pagamento do cliente" onFechar={() => setOutras(false)}>
        <label className="cp-busca">
          <MagnifyingGlass className="ic" aria-hidden />
          <ComMicrofone aoTexto={setBusca}>
            <input value={busca} onChange={(e) => setBusca(e.target.value)} placeholder="Procurar forma de pagamento" aria-label="Procurar forma de pagamento" autoComplete="off" />
          </ComMicrofone>
        </label>
        <div role="listbox" aria-label="Formas de pagamento" className="cp-opts">
          {achadas.map((f) => (
            <button type="button" role="option" aria-selected={pag?.forma_id === f.id} key={f.id} className="cp-opt" onClick={() => escolherForma(f.id)}>
              <span>{f.nome}</span>
              <small>{formaAceitaPrazo(f.tipo) ? "à vista ou a prazo" : "à vista"}</small>
            </button>
          ))}
          {achadas.length === 0 && <p className="cp-vazio">Nenhuma forma com esse nome.</p>}
        </div>
      </Folha>
      {pag && parcelas !== "nunca" && (
        <Suspense fallback={null}>
          <ParcelasFolha
            aberta={parcelas === "aberta"}
            titulo={boleto ? "Parcelas do boleto" : "Parcelas do cartão"}
            plano={plano}
            total={total}
            base={hoje}
            semDatas={!boleto}
            formasEntrada={entradaFormas}
            onFechar={() => setParcelas("fechada")}
            onConfirmar={(p) => {
              aPrazo(pag, { ...p, prazo: undefined });
              setParcelas("fechada");
            }}
          />
        </Suspense>
      )}
    </>
  );
}
