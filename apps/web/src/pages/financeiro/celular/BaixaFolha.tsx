// Folha «Pagar conta» / «Receber conta» no celular (CEL-13A, desenho `pagar.webp`).
// Consome `useBaixaLancamento` (mesma idempotência, trava de duplo toque, código do gerente, encargos, desconto por
// antecipação, crédito do cliente e classificação da baixa do computador) e acrescenta o anexo opcional de comprovante.
import { Check, Paperclip, X } from "@phosphor-icons/react";
import { useEffect, useRef } from "react";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl, plural } from "../../../lib/format";
import { n2, numeroAte } from "../../../lib/numeros";
import { Folha } from "../../../ui/celular/Folha";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Recolhivel } from "../../../ui/celular/Recolhivel";
import { useFecharComPergunta } from "../../../ui/celular/useFecharComPergunta";
import { ErroApoio, ErroOpcoes } from "../../../ui/ErroCarregar";
import { Button, Field, Input, Select } from "../../../ui/ui";
import { useEsperaDoToque } from "../../../ui/useEsperaDoToque";
import { ClassificacaoLinhas } from "../BaixaClassificacao";
import { ComprovanteNaoAnexado } from "../ComprovanteNaoAnexado";
import { dataBRd, OQUE, type Tipo } from "../comum";
import { useBaixaLancamento, type LancBaixa } from "../lancamentos-regras";
import "./financeiro-celular.css";

const CAMPOS_ENCARGOS = ["juros", "multa", "desconto", "tarifa", "excedente", "observacao", "juros_plano_conta_id", "desconto_plano_conta_id", "tarifa_plano_conta_id"];

export function BaixaFolha({ tipo, lanc, onClose, onDone }: { tipo: Tipo; lanc: LancBaixa; onClose: () => void; onDone: () => void }) {
  const [abrirExtras, setAbrirExtras] = useEstadoDaTela(`fin-baixa:${lanc.id}:extras`, false);
  const arquivoRef = useRef<HTMLInputElement>(null);

  const b = useBaixaLancamento(
    tipo,
    lanc,
    () => {
      setAbrirExtras(false);
      onDone();
    },
    (er) => {
      if (CAMPOS_ENCARGOS.some((c) => er[c])) setAbrirExtras(true);
    },
  );
  const { comprovante, setComprovante, falhaAnexo } = b;
  const fecharLimpo = () => {
    b.fechar();
    setAbrirExtras(false);
    // baixa já gravada: fechar recarrega a lista e a conta, como o sucesso
    if (falhaAnexo) onDone();
    else onClose();
  };
  // com o anexo recusado a baixa já está gravada: não há o que salvar, e o aviso na folha já diz o que falta
  const guarda = useFecharComPergunta(!falhaAnexo && (b.tocou || !!comprovante), fecharLimpo);

  // proteção contra toque duplo ao abrir a folha e ao trocar para o aviso do anexo (500 ms)
  const travado = useEsperaDoToque(falhaAnexo ? `anexo:${lanc.id}` : `baixa:${lanc.id}`);
  const formasAtivas = (b.formas.data ?? []).filter((x) => x.ativo);
  const contasAtivas = (b.contas.data?.items ?? []).filter((x) => x.ativo);

  const subtitulo = [
    `Conta nº ${lanc.numero}`,
    lanc.parcelas && lanc.parcelas > 1 ? `parcela ${lanc.parcela} de ${lanc.parcelas}` : "",
    lanc.vencimento ? `vence em ${dataBRd(lanc.vencimento)}` : "",
  ]
    .filter(Boolean)
    .join(" · ");

  const temEncargoSugerido = !!b.sugerido || !!b.sugDesc;
  useEffect(() => {
    if (temEncargoSugerido) {
      setAbrirExtras(true);
    }
  }, [temEncargoSugerido, setAbrirExtras]);
  const pagar = tipo === "pagar";

  const confirmar = () => {
    if (travado || b.salvando) return;
    void b.salvar();
  };

  if (falhaAnexo && comprovante)
    return (
      <Folha
        aberta
        titulo="Comprovante não anexado"
        onFechar={guarda.pedir}
        testid="baixa-folha"
        rodape={
          // «Anexar» fica embaixo, onde estava «Confirmar»: o segundo toque de um toque duplo não descarta o arquivo
          <div className="fin-cel-rodape-pilha">
            <Button type="button" className="cel-bt alto fin-cel-rodape-cheio" disabled={travado || b.reenviando} onClick={fecharLimpo} data-testid="baixa-sem-comprovante">
              Fechar sem anexar
            </Button>
            <Button type="button" className="cel-bt primary alto fin-cel-rodape-cheio" carregando={b.reenviando} disabled={travado || b.reenviando} onClick={() => void b.reenviarComprovante()} data-testid="baixa-reanexar">
              Anexar comprovante novamente
            </Button>
          </div>
        }
      >
        {/* o `span` fica na mesma posição da folha da baixa: a camada da saída segura continua presa ao mesmo nó */}
        <div className="fin-cel-baixa">
          <span ref={guarda.ref} hidden />
          {guarda.node}
          <ComprovanteNaoAnexado nome={comprovante.name} falha={falhaAnexo} />
        </div>
      </Folha>
    );

  return (
    <Folha
      aberta
      titulo={pagar ? "Pagar conta" : "Receber conta"}
      onFechar={guarda.pedir}
      testid="baixa-folha"
      rodape={
        <Button
          type="button"
          className="cel-bt primary alto fin-cel-rodape-cheio"
          carregando={b.salvando}
          disabled={b.salvando || travado}
          onClick={confirmar}
          data-testid="confirmar-baixa"
        >
          {!b.salvando && <Check aria-hidden="true" />}
          {b.salvando
            ? "Registrando…"
            : b.parcial
              ? pagar
                ? "Confirmar pagamento parcial"
                : "Confirmar recebimento parcial"
              : pagar
                ? "Confirmar pagamento"
                : "Confirmar recebimento"}
        </Button>
      }
    >
      <div className="fin-cel-baixa">
        <span ref={guarda.ref} hidden />
        {guarda.node}
        {b.confirmacao}
        {b.gerenteNode}

        <div className="fin-cel-baixa-resumo">
          <strong>{lanc.entidade_nome || lanc.descricao}</strong>
          {lanc.entidade_nome && <small>{lanc.descricao}</small>}
          <small>{subtitulo}</small>
          <span className="fin-cel-baixa-valor">{brl(lanc.saldo)}</span>
          {lanc.valor !== lanc.saldo && <small>Total original: {brl(lanc.valor)}</small>}
        </div>

        {b.erros._ && (
          <div className="note warn" role="alert">
            {b.erros._}
          </div>
        )}

        {b.sugerido && (
          <div className="note" data-testid="baixa-encargos">
            Atraso de {b.sugerido.dias_atraso} {plural(b.sugerido.dias_atraso, "dia", "dias")}: a política da loja sugere multa de {brl(b.sugerido.multa)} e juros de {brl(b.sugerido.juros)}
            {b.sugerido.teto_aplicado ? " (limitado ao teto)" : ""}. Você pode editar os campos Multa e Juros.
          </div>
        )}
        {b.sugDesc && (
          <div className="note" data-testid="baixa-desconto-antecipacao">
            Pagamento antecipado: {pagar ? "pago" : "recebido"} até {dataBRd(b.sugDesc.ate)}, aplica-se o desconto de {numeroAte(Number(b.sugDesc.percentual), 2)} % ({brl(b.sugDesc.desconto)}), e o valor{" "}
            {pagar ? "a pagar" : "a receber"} fica {brl(b.sugDesc.valor_a_pagar)}. Você pode editar o campo Desconto.
          </div>
        )}

        <ErroOpcoes q={b.enc} oque="a multa e os juros sugeridos pela política da loja" />
        <ErroOpcoes q={b.descQ} oque="o desconto por antecipação sugerido" />
        <ErroOpcoes q={b.creditoQ} oque="o crédito do cliente" />
        <ErroApoio consultas={[[b.formas, OQUE.formas], [b.contas, OQUE.contas]]} />

        {b.saldoCredito > 0 && (
          <label className="fin-cel-marca" data-testid="baixa-usar-credito">
            <input
              type="checkbox"
              checked={b.comCredito}
              onChange={(e) => {
                b.setComCredito(e.target.checked);
                if (e.target.checked) b.setF((x) => ({ ...x, valor: n2(Math.min(b.saldo, b.saldoCredito)) }));
              }}
            />
            <span>
              Pagar com o crédito do cliente · saldo <b className="num">{brl(b.saldoCredito)}</b>. A baixa quita a conta sem movimentar o caixa.
            </span>
          </label>
        )}

        <div className="fin-cel-par">
          <Field
            label={pagar ? "Valor pago" : "Valor recebido"}
            req
            error={b.erros.valor}
            hint={b.parcial ? `Baixa parcial: restam ${brl(b.restante)} em aberto` : undefined}
          >
            <Input inputMode="decimal" value={b.f.valor} onChange={(e) => b.set("valor", e.target.value)} data-testid="baixa-valor" />
          </Field>
          <Field label={`Data do ${b.rot.toLowerCase()}`} req error={b.erros.data}>
            <Input type="date" value={b.f.data} onChange={(e) => b.set("data", e.target.value)} />
          </Field>
        </div>

        {!b.comCredito && (
          <>
            <Field label={pagar ? "Conta de débito" : "Conta de crédito"} error={b.erros.conta_bancaria_id}>
              <Select
                value={b.f.conta}
                onChange={(e) => b.set("conta", e.target.value)}
                placeholder="A do lançamento"
                options={contasAtivas.map((x) => ({ value: x.id, label: x.nome }))}
              />
            </Field>

            {formasAtivas.length > 0 && formasAtivas.length <= 6 ? (
              <div className="fin-cel-grupo">
                <span className="fin-cel-rotulo">Forma de {pagar ? "pagamento" : "recebimento"} (vazio = {lanc.forma_nome})</span>
                <Pilulas
                  rotulo={`Forma de ${pagar ? "pagamento" : "recebimento"}`}
                  opcoes={formasAtivas.map((x) => ({ valor: x.id, rotulo: x.nome }))}
                  valor={b.f.forma || null}
                  aoEscolher={(v) => b.set("forma", v === b.f.forma ? "" : v)}
                />
                {b.erros.forma_pagamento_id && <small className="fin-cel-erro">{b.erros.forma_pagamento_id}</small>}
              </div>
            ) : (
              <Field label="Forma" hint={`Vazio = ${lanc.forma_nome}`} error={b.erros.forma_pagamento_id}>
                <Select
                  value={b.f.forma}
                  onChange={(e) => b.set("forma", e.target.value)}
                  placeholder="A do lançamento"
                  options={formasAtivas.map((x) => ({ value: x.id, label: x.nome }))}
                />
              </Field>
            )}

            <Recolhivel classe="fin-recolhivel" titulo="Juros, multa, desconto e tarifa" aberta={abrirExtras} aoAlternar={setAbrirExtras} sempreMontada>
              <div className="fin-cel-baixa">
                <div className="fin-cel-par">
                  <Field label="Juros" error={b.erros.juros}>
                    <Input
                      inputMode="decimal"
                      value={b.f.juros}
                      onChange={(e) => {
                        b.tocouEncargos.current = true;
                        b.set("juros", e.target.value);
                      }}
                      placeholder="0,00"
                    />
                  </Field>
                  <Field label="Multa" error={b.erros.multa}>
                    <Input
                      inputMode="decimal"
                      value={b.f.multa}
                      onChange={(e) => {
                        b.tocouEncargos.current = true;
                        b.set("multa", e.target.value);
                      }}
                      placeholder="0,00"
                    />
                  </Field>
                </div>
                <div className="fin-cel-par">
                  <Field label="Desconto" error={b.erros.desconto}>
                    <Input
                      inputMode="decimal"
                      value={b.f.desconto}
                      onChange={(e) => {
                        b.tocouDesconto.current = true;
                        b.set("desconto", e.target.value);
                      }}
                      placeholder="0,00"
                      data-testid="baixa-desconto"
                    />
                  </Field>
                  <Field label="Tarifa bancária" error={b.erros.tarifa}>
                    <Input inputMode="decimal" value={b.f.tarifa} onChange={(e) => b.set("tarifa", e.target.value)} placeholder="0,00" data-testid="baixa-tarifa" />
                  </Field>
                </div>
                {tipo === "receber" && !!lanc.pessoa_id && (
                  <Field label="Recebido a mais" hint="Convertido em crédito do cliente (não é receita)" error={b.erros.excedente}>
                    <Input inputMode="decimal" value={b.f.excedente} onChange={(e) => b.set("excedente", e.target.value)} placeholder="0,00" data-testid="baixa-excedente" />
                  </Field>
                )}
                <Field label="Observação" error={b.erros.observacao}>
                  <Input value={b.f.obs} onChange={(e) => b.set("obs", e.target.value)} />
                </Field>
                <ClassificacaoLinhas tipo={tipo} valores={b.valoresLinhas} valor={b.classif} onChange={b.setClassif} erros={b.erros} />
              </div>
            </Recolhivel>
          </>
        )}

        {b.comCredito && (
          <Field label="Observação" error={b.erros.observacao}>
            <Input value={b.f.obs} onChange={(e) => b.set("obs", e.target.value)} />
          </Field>
        )}

        <div className="fin-cel-comprovante-box">
          <button type="button" className="fin-cel-comprovante" onClick={() => arquivoRef.current?.click()} data-testid="baixa-anexar">
            <span className="fin-cel-comprovante-tx">
              <Paperclip aria-hidden="true" size={20} />
              <span>
                <span>{comprovante ? comprovante.name : "Anexar comprovante"}</span>
                <small>{comprovante ? "Será enviado junto com a baixa" : "Foto ou PDF (opcional)"}</small>
              </span>
            </span>
          </button>
          {comprovante && (
            <button
              type="button"
              className="cel-topo-bt"
              aria-label="Remover comprovante"
              onClick={() => {
                setComprovante(null);
                if (arquivoRef.current) arquivoRef.current.value = "";
              }}
            >
              <X aria-hidden="true" />
            </button>
          )}
          <input
            ref={arquivoRef}
            type="file"
            hidden
            accept="application/pdf,image/jpeg,image/png,image/gif,image/webp"
            aria-label="Comprovante da baixa"
            onChange={(e) => setComprovante(e.target.files?.[0] ?? null)}
          />
        </div>
      </div>
    </Folha>
  );
}
