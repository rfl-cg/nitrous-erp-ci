// «Analisar aprovação» de pagamento no celular (CEL-13A, desenho `aprovar.webp`).
// Consome `useDecidirAprovacao` e `Mudancas` de `ui/AprovacaoCaixa` (zero lógica duplicada).
import type { Schemas } from "@nitrous/api-client";
import { Check } from "@phosphor-icons/react";
import { useLayoutEffect, useRef } from "react";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl, dataHoraBR } from "../../../lib/format";
import { parseNum } from "../../../lib/numeros";
import { Mudancas, useDecidirAprovacao } from "../../../ui/AprovacaoCaixa";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { Folha } from "../../../ui/celular/Folha";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { useFecharComPergunta } from "../../../ui/celular/useFecharComPergunta";
import { useLayer } from "../../../ui/layers";
import { Button, Field, Textarea } from "../../../ui/ui";
import { dataBRd } from "../comum";
import "./financeiro-celular.css";

type Props = {
  l: Schemas["Lancamento"];
  situacao: Schemas["AprovacaoSituacao"];
  ap: Schemas["Aprovacao"];
  aoVoltar: () => void;
  aoDecidir: () => void;
};

export function AprovarPagamentoCelular({ l, situacao: s, ap, aoVoltar, aoDecidir }: Props) {
  const ref = useRef<HTMLDivElement>(null);
  useLayer(true, ref, aoVoltar, false, true);
  const { aprovar, rejeitar, enviando } = useDecidirAprovacao(ap.id, () => {
    setRecusando(false);
    setMotivo("");
    aoDecidir();
  });
  const [recusando, setRecusando] = useEstadoDaTela(`fin-aprovar:${ap.id}:recusando`, false);
  const [motivo, setMotivo] = useEstadoDaTela(`fin-aprovar:${ap.id}:motivo`, "");
  const fecharRecusa = () => {
    setRecusando(false);
    setMotivo("");
  };
  const guardaRecusa = useFecharComPergunta(recusando && !!motivo.trim(), fecharRecusa);
  const excValor = s.limite ? parseNum(s.valor) - parseNum(s.limite) : 0;

  useLayoutEffect(() => {
    window.scrollTo(0, 0);
  }, []);

  return (
    <div className="fin-cel" ref={ref}>
      <Tela
        nome={`aprovar-pagamento:${l.id}`}
        testid="aprovar-celular"
        topo={<Topo titulo="Analisar aprovação" subtitulo={`Solicitada por ${ap.solicitante} em ${dataHoraBR(ap.solicitada_em)}`} aoVoltar={aoVoltar} />}
        rodape={
          <RodapeTarefa
            secundaria={{ rotulo: "Rejeitar", aoTocar: () => setRecusando(true), testid: "rejeitar" }}
            acao={{ rotulo: "Aprovar", icone: Check, aoTocar: aprovar, carregando: enviando, rotuloCarregando: "Enviando…", testid: "aprovar" }}
          />
        }
      >
        <section className="cel-cartao fin-cel-cartao">
          <h2>{l.entidade_nome || l.descricao}</h2>
          <p className="fin-cel-mudo">
            Conta nº {l.numero}
            {l.entidade_nome ? ` · ${l.descricao}` : ""} · vence em {dataBRd(l.vencimento)}
          </p>
          <dl className="fin-cel-dl">
            <div>
              <dt>Valor base</dt>
              <dd>{brl(l.valor_base)}</dd>
            </div>
            {parseNum(l.juros) > 0 && (
              <div>
                <dt>Juros</dt>
                <dd>+ {brl(l.juros)}</dd>
              </div>
            )}
            {parseNum(l.desconto) > 0 && (
              <div>
                <dt>Desconto</dt>
                <dd>− {brl(l.desconto)}</dd>
              </div>
            )}
            <div className="fin-cel-dl-destaque">
              <dt>Total</dt>
              <dd>{brl(l.valor)}</dd>
            </div>
          </dl>
        </section>

        {(s.limite || ap.teto || ap.teto_resumo) && (
          <section className="cel-cartao fin-cel-cartao">
            {s.limite && (
              <>
                <p className="fin-cel-mudo">Limite autorizado</p>
                <strong className="fin-cel-valor-destaque">{brl(s.limite)}</strong>
              </>
            )}
            {excValor > 0 && <span className="fin-cel-aviso">Valor acima do limite em {brl(excValor)}</span>}
            {ap.teto && <p className="fin-cel-mudo">Aprovar libera: {ap.teto}.</p>}
            {ap.teto_resumo && <p className="fin-cel-mudo">{ap.teto_resumo}</p>}
          </section>
        )}

        {ap.motivo_pedido && (
          <section className="cel-cartao fin-cel-cartao">
            <p className="fin-cel-mudo">Justificativa</p>
            <p>{ap.motivo_pedido}</p>
          </section>
        )}

        {s.alteracao && ap.mudancas && (
          <section className="cel-cartao fin-cel-cartao">
            <p className="fin-cel-mudo">Alterações</p>
            <Mudancas m={ap.mudancas} />
          </section>
        )}

        <Folha
          aberta={recusando}
          titulo="Rejeitar aprovação"
          onFechar={guardaRecusa.pedir}
          rodape={
            <Button
              type="button"
              className="cel-bt primary alto fin-cel-rodape-cheio"
              disabled={enviando || !motivo.trim()}
              data-testid="confirmar-rejeicao"
              onClick={() => void rejeitar(motivo)}
            >
              Confirmar rejeição
            </Button>
          }
        >
          <span ref={guardaRecusa.ref} hidden />
          {guardaRecusa.node}
          <Field label="Motivo da rejeição">
            <Textarea
              rows={3}
              value={motivo}
              maxLength={300}
              onChange={(e) => setMotivo(e.target.value)}
              aria-label="Motivo da rejeição"
              data-testid="motivo-rejeicao"
            />
          </Field>
        </Folha>
      </Tela>
    </div>
  );
}
