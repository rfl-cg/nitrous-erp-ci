// «Analisar aprovação» no celular (CEL-06, desenho `aprovar`): o que foi pedido, quanto passa da alçada e a decisão.
// O pedido e a decisão são os da caixa de aprovação (`ui/AprovacaoCaixa`); aqui é a tela de quem decide no telefone.
import { Check } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { useLayoutEffect, useRef, useState } from "react";
import type { Schemas } from "@nitrous/api-client";
import { brl, contagem, dataHoraBR } from "../../../lib/format";
import { n2, parseNum, virgula } from "../../../lib/numeros";
import { Mudancas, useDecidirAprovacao } from "../../../ui/AprovacaoCaixa";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { Folha } from "../../../ui/celular/Folha";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { useLayer } from "../../../ui/layers";
import { Button, Field } from "../../../ui/ui";

type Props = {
  d: Schemas["Pedido"];
  /** «Venda nº 1045», como no título da página. */
  documento: string;
  situacao: Schemas["AprovacaoSituacao"];
  ap: Schemas["Aprovacao"];
  aoVoltar: () => void;
  aoDecidir: () => void;
};

export function AprovarNoCelular({ d, documento, situacao: s, ap, aoVoltar, aoDecidir }: Props) {
  const ref = useRef<HTMLDivElement>(null);
  useLayer(true, ref, aoVoltar, false, true); // o «voltar» do aparelho volta à página do documento
  const { aprovar, rejeitar, enviando } = useDecidirAprovacao(ap.id, aoDecidir);
  const [recusando, setRecusando] = useState(false);
  const [motivo, setMotivo] = useState("");
  const excedente = s.limite_desconto && s.desconto ? parseNum(s.desconto) - parseNum(s.limite_desconto) : 0;
  const excValor = s.limite ? parseNum(s.valor) - parseNum(s.limite) : 0;
  const medio = parseNum(s.desconto);
  // quem chegou aqui rolado começa pelo cliente e pelo total; na volta, a página repõe a posição dela
  useLayoutEffect(() => {
    window.scrollTo(0, 0); // entre chaves: o navegador novo devolve uma promessa, e o React a chamaria ao fechar a tela
  }, []);
  return (
    <div className="vd-cel" ref={ref}>
      <Tela
        nome="aprovar"
        testid="aprovar-celular"
        topo={<Topo titulo="Analisar aprovação" subtitulo={`Solicitada por ${ap.solicitante} em ${dataHoraBR(ap.solicitada_em)}`} aoVoltar={aoVoltar} />}
        rodape={
          <RodapeTarefa secundaria={{ rotulo: "Rejeitar", aoTocar: () => setRecusando(true) }} acao={{ rotulo: "Aprovar", icone: Check, aoTocar: aprovar, carregando: enviando, rotuloCarregando: "Enviando…" }} />
        }
      >
        <section className="cel-cartao vd-cartao">
          <h2>{d.cliente_nome || "Consumidor"}</h2>
          <p className="vd-mudo">
            {documento} · {contagem(d.itens.length, "item", "itens")}
          </p>
          <dl className="vd-totais">
            <div>
              <dt>Subtotal</dt>
              <dd>{brl(parseNum(d.total_produtos) + parseNum(d.total_servicos))}</dd>
            </div>
            {parseNum(d.desconto_valor) > 0 && (
              <div>
                <dt>Desconto</dt>
                <dd>− {brl(d.desconto_valor)}</dd>
              </div>
            )}
            {parseNum(d.frete) > 0 && (
              <div>
                <dt>Frete</dt>
                <dd>{brl(d.frete)}</dd>
              </div>
            )}
            <div className="vd-total">
              <dt>Total</dt>
              <dd>{brl(d.total)}</dd>
            </div>
          </dl>
        </section>
        {((d.custo_visivel && d.margem_pct) || s.limite_desconto || s.limite || medio > 0) && (
          <div className="vd-par">
            {d.custo_visivel && d.margem_pct && (
              <section className="cel-cartao vd-cartao">
                <p className="vd-mudo">Lucro {d.etapa === "venda" ? "da venda" : "do orçamento"}</p>
                <strong>{brl(d.lucro)}</strong>
                <small>Margem {n2(d.margem_pct)} %</small>
              </section>
            )}
            {(s.limite_desconto || s.limite || medio > 0) && (
              <section className="cel-cartao vd-cartao">
                {(s.limite_desconto || s.limite) && (
                  <>
                    <p className="vd-mudo">Limite autorizado</p>
                    <strong>{s.limite_desconto ? `${virgula(s.limite_desconto)} %` : brl(s.limite)}</strong>
                  </>
                )}
                {medio > 0 && <small>Desconto médio: {virgula(s.desconto)} %</small>}
                {excedente > 0 && <small className="vd-aviso">Excedente de {n2(excedente)} %</small>}
                {s.limite_desconto && s.limite && <small>Valor de até {brl(s.limite)}</small>}
                {excValor > 0 && <small className="vd-aviso">Valor acima do limite em {brl(excValor)}</small>}
              </section>
            )}
          </div>
        )}
        {ap.motivo_pedido && (
          <section className="cel-cartao vd-cartao">
            <p className="vd-mudo">Justificativa</p>
            <p>{ap.motivo_pedido}</p>
          </section>
        )}
        {ap.teto && <p className="vd-mudo">Aprovar libera: {ap.teto}.</p>}
        {ap.teto_resumo && <p className="vd-mudo">{ap.teto_resumo}</p>}
        {s.alteracao && ap.mudancas && (
          <section className="cel-cartao vd-cartao">
            <p className="vd-mudo">Alterações</p>
            <Mudancas m={ap.mudancas} />
          </section>
        )}
        {d.cliente_id && (
          <Link to="/cadastros/clientes/$id" params={{ id: d.cliente_id }} className="btn cel-bt alto">
            Ver cliente
          </Link>
        )}
        <Folha
          aberta={recusando}
          titulo="Rejeitar aprovação"
          onFechar={() => setRecusando(false)}
          rodape={
            <Button type="button" className="cel-bt primary alto" disabled={enviando || !motivo.trim()} data-testid="confirmar-rejeicao" onClick={() => void rejeitar(motivo)}>
              Confirmar rejeição
            </Button>
          }
        >
          <Field label="Motivo da rejeição">
            <textarea rows={3} value={motivo} maxLength={300} onChange={(e) => setMotivo(e.target.value)} aria-label="Motivo da rejeição" data-testid="motivo-rejeicao" />
          </Field>
        </Folha>
      </Tela>
    </div>
  );
}
