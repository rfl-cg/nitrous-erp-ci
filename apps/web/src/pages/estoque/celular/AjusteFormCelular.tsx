// Novo ajuste de estoque no celular (CEL-12): entrada ou saída, busca com câmera/código, Stepper por produto,
// lote (entrada e saída), motivo de perda, frete, observações e folha de confirmação mostrando o que vai mudar no saldo.
import { useNavigate } from "@tanstack/react-router";
import { useId, useRef } from "react";
import { brl } from "../../../lib/format";
import { comUnidade, n2, parseNum, qtd, virgula } from "../../../lib/numeros";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { useIrParaErro } from "../../../lib/ir-para-erro";
import { useSaidaSegura } from "../../../lib/saida-segura";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { Folha } from "../../../ui/celular/Folha";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { ErroOpcoes } from "../../../ui/ErroCarregar";
import { LinhaProduto } from "../../../ui/LinhaProduto";
import { Stepper } from "../../campo/Stepper";
import { useAjusteForm } from "../ajustesRegras";
import type { LinhaQtd } from "../comum";
import { CamposLote, EscolherLote, loteVazio, resumoLotes } from "../loteComum";
import { BuscaProdutoEstoque, FolhaLeitorCodigo, useProdutoPorCodigo, textoCusto, useRolarAoTopo } from "./comum-celular";
import "./estoque-celular.css";

/** No celular o erro aparece num campo do `Field` (lote) ou na linha `.est-erro`. */
const SELETOR_ERRO_DO_CELULAR = ".has-error, .est-erro";

export default function AjusteFormCelular() {
  useRolarAoTopo();
  const nav = useNavigate();
  const liberar = useRef<() => void>(() => {});
  const { me, confirmNode, tocou, setTocou, tipo, trocarTipo, linhas, setLinhas, frete, setFrete, obs, setObs, motivo, setMotivo, erros, motivos, num, adicionar, total, salvar, salvando } = useAjusteForm("1", () => liberar.current(), true);
  const saida = useSaidaSegura(tocou);
  liberar.current = saida.liberar;
  const [leitorAberto, setLeitorAberto] = useEstadoDaTela("ajuste:leitor", false);
  const [escolhendoLote, setEscolhendoLote] = useEstadoDaTela<number | null>("ajuste:escolhendo-lote", null);
  const [confirmando, setConfirmando] = useEstadoDaTela("ajuste:confirmando", false);
  const buscaRef = useRef<HTMLDivElement>(null);
  const irParaErro = useIrParaErro(SELETOR_ERRO_DO_CELULAR);

  const idFrete = useId();
  const idMotivo = useId();
  const idObs = useId();

  const patchLinha = (i: number, p: Partial<LinhaQtd>) =>
    setLinhas((ls) => ls.map((l, j) => (j === i ? { ...l, ...p } : l)));

  const alterarQtd = (i: number, n: number) => {
    setTocou(true);
    if (n <= 0) {
      setLinhas((ls) => ls.filter((_, j) => j !== i));
      return;
    }
    patchLinha(i, { quantidade: virgula(String(n)), lotes_saida: undefined });
  };

  const { lerCodigo, abrirCom } = useProdutoPorCodigo(async (id) => {
    setTocou(true);
    await adicionar(id);
  });

  const saldoDepois = (l: LinhaQtd) => (parseNum(l.saldo) || 0) + (tipo === "entrada" ? 1 : -1) * (parseNum(l.quantidade) || 0);
  const unidades = linhas.reduce((s, l) => s + (parseNum(l.quantidade) || 0), 0);
  const temSemCusto = linhas.some((l) => l.custo === "");

  const irAoCampo = (rotulo?: string) => () => {
    const alvo = rotulo ? document.querySelector<HTMLElement>(`[aria-label="${CSS.escape(rotulo)}"]`) : buscaRef.current;
    alvo?.scrollIntoView({ behavior: "smooth", block: "center" });
    if (rotulo) alvo?.focus({ preventScroll: true });
  };
  // entrada de produto com lote: o servidor exige o lote e, quando obrigatória, a validade (CamposLote)
  const semLote = tipo === "entrada" ? linhas.find((l) => l.controla_lote && !l.lote?.lote.trim()) : undefined;
  const semValidade = tipo === "entrada" ? linhas.find((l) => l.controla_lote && l.validade_obrigatoria !== false && !l.lote?.validade) : undefined;
  const falta =
    linhas.length === 0
      ? { texto: "Adicione um produto", ir: irAoCampo() }
      : linhas.some((l) => !(parseNum(l.quantidade) > 0))
        ? { texto: "Informe a quantidade", ir: irAoCampo() }
        : semLote
          ? { texto: `Informe o lote de ${semLote.nome}`, ir: irAoCampo(`Lote de ${semLote.nome}`) }
          : semValidade
            ? { texto: `Informe a validade do lote de ${semValidade.nome}`, ir: irAoCampo(`Validade do lote de ${semValidade.nome}`) }
            : null;

  /** A resposta recusada fecha a confirmação e leva ao primeiro campo com erro. */
  const gravar = async () => {
    await salvar(() => setConfirmando(false));
    irParaErro();
  };

  const alvoLote = escolhendoLote !== null ? linhas[escolhendoLote] : undefined;
  const nomeMotivo = (motivos.data ?? []).find((m) => m.id === motivo)?.nome;

  return (
    <div className="est-cel" onInput={() => setTocou(true)}>
      {saida.node}
      {confirmNode}
      <Tela
        nome="estoque-ajuste-novo"
        topo={
          <Topo
            titulo={num.data ? `Novo ajuste · nº ${num.data.ajustes + 1}` : "Novo ajuste"}
            subtitulo={me.data?.loja_atual?.nome}
            aoVoltar={() => void nav({ to: "/estoque/ajustes" })}
          />
        }
        rodape={
          <RodapeTarefa
            resumo={{
              rotulo: `${linhas.length} ${linhas.length === 1 ? "produto" : "produtos"}`,
              valor: temSemCusto ? `${qtd(unidades)} ${unidades === 1 ? "unidade" : "unidades"}` : brl(total),
            }}
            acao={{
              rotulo: "Revisar e salvar",
              falta,
              aoTocar: () => setConfirmando(true),
              testid: "salvar-ajuste",
            }}
          />
        }
      >
        <Secao titulo="Tipo do ajuste">
          <Pilulas
            rotulo="Movimentação"
            valor={tipo}
            aoEscolher={(v) => void trocarTipo(v as "entrada" | "saida")}
            opcoes={[
              { valor: "entrada", rotulo: "Entrada" },
              { valor: "saida", rotulo: "Saída" },
            ]}
          />
          <p className="est-mudo">
            {tipo === "entrada" ? "Soma ao saldo de estoque da loja atual." : "Retira do saldo de estoque da loja atual."}
          </p>
        </Secao>

        <div ref={buscaRef}>
          <BuscaProdutoEstoque
            aoEscolher={(s) => {
              setTocou(true);
              void adicionar(s.id);
            }}
            aoLerCodigo={() => setLeitorAberto(true)}
            abrirCom={abrirCom}
          />
        </div>
        {erros.itens && <p className="est-erro" role="alert">{erros.itens}</p>}

        {linhas.length > 0 && (
          <Secao titulo="Produtos">
            <div className="cel-cartao">
              <ul className="lp-lista" aria-label="Itens do ajuste">
                {linhas.map((l, i) => {
                  const qNum = parseNum(l.quantidade) || 0;
                  const dep = saldoDepois(l);
                  return (
                    <LinhaProduto
                      key={l.item_id}
                      foto={l.foto_id}
                      nome={l.nome}
                      secundaria={l.codigo}
                      colunas={[
                        { titulo: "Saldo atual", valor: comUnidade(qtd(l.saldo), l.unidade) },
                        { titulo: "Saldo depois", valor: comUnidade(qtd(dep), l.unidade), tom: dep < 0 ? "perigo" : undefined },
                        l.custo !== "" ? { titulo: "Custo", valor: textoCusto(l.custo) } : false,
                      ]}
                      controle={
                        <Stepper
                          lixeira
                          nome={l.nome}
                          unidade={l.unidade}
                          valor={qNum}
                          onMenos={() => alterarQtd(i, Math.max(0, qNum - 1))}
                          onMais={() => alterarQtd(i, qNum + 1)}
                          onDigitar={(n) => alterarQtd(i, n)}
                        />
                      }
                    >
                      {erros[`itens.${i}.quantidade`] && <p className="est-erro">{erros[`itens.${i}.quantidade`]}</p>}
                      {tipo === "entrada" && l.controla_lote && (
                        <div className="est-lote-bloco">
                          <CamposLote
                            nome={l.nome}
                            valor={l.lote ?? loteVazio()}
                            onChange={(v) => patchLinha(i, { lote: v })}
                            obrigatorioValidade={l.validade_obrigatoria !== false}
                            erros={{ lote: erros[`itens.${i}.lote`], validade: erros[`itens.${i}.validade`], fabricacao: erros[`itens.${i}.fabricacao`] }}
                          />
                        </div>
                      )}
                      {tipo === "saida" && l.controla_lote && (
                        <div className="est-lote-bloco">
                          <button type="button" className="est-lote-bt" onClick={() => setEscolhendoLote(i)} data-testid="escolher-lote">
                            {l.lotes_saida?.length ? `Lote: ${resumoLotes(l.lotes_saida)}` : "Lote: automático (vence primeiro) · Selecionar"}
                          </button>
                        </div>
                      )}
                    </LinhaProduto>
                  );
                })}
              </ul>
            </div>
          </Secao>
        )}

        <Secao titulo="Detalhes e motivo">
          <div className="cel-cartao est-cartao">
            {tipo === "saida" && <ErroOpcoes q={motivos} oque="os motivos de perda" />}
            {tipo === "saida" && (motivos.data ?? []).length > 0 && (
              <div className="est-campo">
                <label htmlFor={idMotivo}>Motivo da perda (opcional)</label>
                <select id={idMotivo} value={motivo} onChange={(e) => { setTocou(true); setMotivo(e.target.value); }}>
                  <option value="">Ajuste comum, sem motivo</option>
                  {(motivos.data ?? []).map((m) => (
                    <option key={m.id} value={m.id}>
                      {m.nome}
                    </option>
                  ))}
                </select>
                <span className="est-campo-ajuda">Registra a saída como perda (quebra, vencimento, furto). O frete não se aplica a perdas.</span>
                {erros.motivo_id && <span className="est-erro">{erros.motivo_id}</span>}
              </div>
            )}
            <div className="est-campo">
              <label htmlFor={idFrete}>Valor do frete (R$)</label>
              <input
                id={idFrete}
                inputMode="decimal"
                value={frete}
                onChange={(e) => setFrete(e.target.value)}
                onBlur={(e) => e.target.value && setFrete(n2(e.target.value))}
                placeholder="0,00"
              />
              {erros.frete && <span className="est-erro">{erros.frete}</span>}
            </div>
            <div className="est-campo">
              <label htmlFor={idObs}>Observações</label>
              <textarea id={idObs} rows={3} value={obs} onChange={(e) => setObs(e.target.value)} placeholder="Ex.: contagem de inventário ou avaria" />
            </div>
            <dl className="est-totais">
              <div className="est-total-linha">
                <dt>Valor total</dt>
                <dd data-testid="total-ajuste">{temSemCusto ? "Sem custo" : brl(total)}</dd>
              </div>
            </dl>
          </div>
        </Secao>
      </Tela>

      <FolhaLeitorCodigo aberta={leitorAberto} aoFechar={() => setLeitorAberto(false)} aoLer={lerCodigo} />

      {alvoLote && escolhendoLote !== null && (
        <EscolherLote
          open
          onClose={() => setEscolhendoLote(null)}
          itemId={alvoLote.item_id}
          nome={alvoLote.nome}
          quantidade={alvoLote.quantidade}
          uso="saida"
          inicial={alvoLote.lotes_saida}
          onUsar={(ls) => patchLinha(escolhendoLote, { lotes_saida: ls })}
        />
      )}

      {/* Confirmação que explica exatamente o que vai mudar no saldo */}
      <Folha
        aberta={confirmando}
        titulo="Confirmar ajuste de estoque"
        onFechar={() => setConfirmando(false)}
        testid="folha-confirmar-ajuste"
        rodape={
          <RodapeTarefa
            secundaria={{ rotulo: "Voltar", aoTocar: () => setConfirmando(false) }}
            acao={{
              rotulo: "Confirmar ajuste",
              rotuloCarregando: "Salvando…",
              carregando: salvando,
              aoTocar: gravar,
              testid: "confirmar-ajuste",
            }}
          />
        }
      >
        <div className="est-filtros">
          <p className="est-mudo">
            {tipo === "entrada" ? "Entrada" : nomeMotivo ? `Saída como perda (${nomeMotivo})` : "Saída"} na loja{" "}
            <strong>{me.data?.loja_atual?.nome}</strong>. O saldo de cada produto será atualizado imediatamente:
          </p>
          <div className="cel-cartao">
            <ul className="lp-lista" aria-label="Resumo das alterações de saldo">
              {linhas.map((l) => {
                const dep = saldoDepois(l);
                return (
                  <LinhaProduto
                    key={l.item_id}
                    foto={l.foto_id}
                    nome={l.nome}
                    colunas={[
                      {
                        titulo: tipo === "entrada" ? "Entrada" : "Saída",
                        valor: `${tipo === "entrada" ? "+" : "−"}${comUnidade(qtd(l.quantidade), l.unidade)}`,
                        tom: tipo === "entrada" ? "ok" : "perigo",
                      },
                      { titulo: "Saldo atual", valor: comUnidade(qtd(l.saldo), l.unidade) },
                      { titulo: "Saldo novo", valor: comUnidade(qtd(dep), l.unidade), tom: dep < 0 ? "perigo" : undefined },
                    ]}
                  />
                );
              })}
            </ul>
          </div>
          {!temSemCusto && (
            <dl className="est-totais">
              <div className="est-total-linha">
                <dt>Valor total</dt>
                <dd>{brl(total)}</dd>
              </div>
            </dl>
          )}
        </div>
      </Folha>
    </div>
  );
}
