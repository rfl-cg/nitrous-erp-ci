import { ApiError } from "@nitrous/api-client";
import { Buildings, CalendarBlank, Certificate, Check, LockKey, Receipt } from "@phosphor-icons/react";
import { useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useRef, useState } from "react";
import { msgErroCampo, msgErroLocal } from "../../lib/erro";
import { dataBR, digits, formatDoc } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { Button, Spinner, useToast } from "../../ui/ui";
import { useConfigFiscal } from "../fiscal/comum";
import { corpoSalvarConfig, dadosDaConfig, enviarCertificadoA1, ultimoDaSerie } from "../fiscal/config-corpo";
import { ResultadoChecagem, useHomologacao } from "../fiscal/Homologacao";
import { Corpo, Rodape, semPermissao, Seta, TelaSemPermissao, type Ctx } from "./comum";
import "./telas-dia.css";

// ONB-02 · tela 8 «Notas fiscais»: certificado A1, numeração e o roteiro de homologação que já existem no fiscal. Nada é
// emitido sem a pessoa tocar em «Emitir teste», e só em homologação (o servidor recusa o resto).
const ICONE = <Receipt className="ic" />;
const TITULO = "Vamos emitir notas?";

export function TelaNotas({ ctx }: { ctx: Ctx }) {
  if (semPermissao(ctx.status, "notas")) return <TelaSemPermissao ctx={ctx} id="notas" icone={ICONE} titulo={TITULO} />;
  return <Notas ctx={ctx} />;
}

type Serie = { serie: string; proximo: string };
const MODELOS = [{ chave: "nfe", modelo: 55, nome: "NF-e (modelo 55)", curto: "NF-e" }, { chave: "nfce", modelo: 65, nome: "NFC-e (modelo 65)", curto: "NFC-e" }] as const;

function Notas({ ctx }: { ctx: Ctx }) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const cfg = useConfigFiscal(ctx.loja, true);
  const homologacao = useHomologacao();
  const campoArquivo = useRef<HTMLInputElement>(null);
  const [arquivo, setArquivo] = useState<File | null>(null);
  const [senha, setSenha] = useState("");
  const [enviando, setEnviando] = useState(false);
  const [erro, setErro] = useState<{ senha?: string; geral?: string }>({});
  // só o que a pessoa digitou; o resto vem sempre do servidor (o teste em homologação consome números)
  const [digitado, setDigitado] = useState<Partial<Record<"nfe" | "nfce", Serie>>>({});
  const c = cfg.data?.certificado;
  const valido = !!c && c.situacao !== "vencido";
  const outroCNPJ = !!erro.geral && /outro CNPJ/.test(erro.geral);
  const podeNumerar = can("fiscal.auxiliares.editar");

  const series: Record<"nfe" | "nfce", Serie> | null = cfg.data
    ? {
        nfe: digitado.nfe ?? { serie: String(cfg.data.nfe.serie), proximo: String(cfg.data.nfe.ultimo + 1) },
        nfce: digitado.nfce ?? { serie: String(cfg.data.nfce.serie), proximo: String(cfg.data.nfce.ultimo + 1) },
      }
    : null;

  const enviar = async () => {
    if (!arquivo) return;
    setEnviando(true);
    setErro({});
    try {
      await enviarCertificadoA1(ctx.loja, arquivo, senha, cfg.data?.atualizado_em);
      setArquivo(null);
      setSenha("");
      await qc.invalidateQueries({ queryKey: ["fiscal-config"] });
    } catch (e) {
      const daSenha = e instanceof ApiError ? e.fields.senha : undefined;
      setErro(daSenha ? { senha: daSenha } : { geral: msgErroCampo(e, ["arquivo"], "Não foi possível enviar o certificado.") });
    } finally {
      setEnviando(false);
    }
  };

  const salvarNumeracao = async () => {
    const mudados = MODELOS.filter((m) => {
      const s = digitado[m.chave];
      return !!s && !!cfg.data && (Number(s.serie) !== cfg.data[m.chave].serie || Number(s.proximo) !== cfg.data[m.chave].ultimo + 1);
    });
    if (!mudados.length || !podeNumerar || !cfg.data) return true;
    const antes = cfg.data;
    const v = dadosDaConfig(antes);
    for (const m of mudados) {
      const s = digitado[m.chave]!;
      v[m.chave] = { ...v[m.chave], serie: Number(s.serie), ultimo: Math.max(Number(s.proximo) - 1, 0) } as never;
    }
    try {
      await api.call(api.client.PUT("/fiscal/config", { params: { query: { loja_id: ctx.loja } }, body: corpoSalvarConfig({ v, antes, versao: antes.atualizado_em, numeracoes: antes.numeracoes ?? [] }) }));
      await qc.invalidateQueries({ queryKey: ["fiscal-config"] });
      setDigitado({});
      return true;
    } catch (e) {
      toast(msgErroLocal(e, "Não foi possível salvar a numeração."), "erro");
      return false;
    }
  };
  const mudarSerie = (chave: "nfe" | "nfce", modelo: 55 | 65, serie: string) => {
    if (!cfg.data) return;
    const ambiente = cfg.data[chave].ambiente;
    setDigitado({ ...digitado, [chave]: { serie, proximo: String(ultimoDaSerie(cfg.data.numeracoes ?? [], modelo, Number(serie), ambiente) + 1) } });
  };

  const { ultimo, emCurso, ocupado, checagem, podeRodar } = homologacao;
  const rodando = ocupado || emCurso;
  const protocolo = ultimo?.passos.find((p) => p.protocolo)?.protocolo;
  const falhou = ultimo?.passos.find((p) => p.status === "erro");

  return (
    <section className="cfg-scr" data-s="notas">
      <Corpo icone={ICONE} titulo={TITULO} lead="Envie o certificado digital A1. Conferimos na hora e fazemos uma nota de teste, sem valor fiscal.">
        {estadoDaLista(cfg, false) === "erro" ? <ErroCarregar q={cfg} oque="a configuração fiscal" /> : !cfg.data || !series ? <Spinner /> : (
          <>
            <button type="button" className="cfg-drop" onClick={() => campoArquivo.current?.click()} data-testid="cfg-cert-escolher">
              <span className="di"><Certificate className="ic" style={{ width: 26, height: 26 }} /></span>
              <span>
                <b>{arquivo ? arquivo.name : c ? "Trocar o certificado" : "Enviar o certificado (.pfx)"}</b>
                <small>O arquivo que a certificadora mandou. Fica cifrado.</small>
              </span>
            </button>
            <input ref={campoArquivo} type="file" accept=".pfx,.p12" hidden data-testid="cfg-cert-arquivo" onChange={(e) => { setArquivo(e.target.files?.[0] ?? null); setErro({}); e.target.value = ""; }} />
            {arquivo && (
              <form className="cfg-cert-senha" onSubmit={(e) => { e.preventDefault(); void enviar(); }}>
                <label className="cfg-fld">
                  <span>Senha do certificado</span>
                  <input className="cfg-in" type="password" autoComplete="off" value={senha} onChange={(e) => setSenha(e.target.value)} aria-invalid={!!erro.senha} data-testid="cfg-cert-senha" />
                </label>
                <Button type="submit" className="primary" carregando={enviando} data-testid="cfg-cert-enviar">Enviar e conferir</Button>
              </form>
            )}
            {(erro.senha || erro.geral) && <p className="cfg-err" role="alert" data-testid="cfg-cert-erro">{erro.senha || erro.geral}</p>}
            {outroCNPJ && (
              <ul className="cfg-stl cfg-cert-lista">
                <li><span className="sti"><Buildings className="ic" /></span><span className="stt"><b>CNPJ</b><small>O do certificado é diferente do da loja</small></span><span className="cfg-tag warn">CNPJ não confere</span></li>
              </ul>
            )}
            {c && !outroCNPJ && (
              <ul className="cfg-stl cfg-cert-lista" data-testid="cfg-cert-conferido">
                <li>
                  <span className="sti"><CalendarBlank className="ic" /></span>
                  <span className="stt"><b>Validade</b><small>Até {dataBR(c.valido_ate)} · {c.dias_para_vencer > 0 ? `faltam ${c.dias_para_vencer} dias` : "vencido"}</small></span>
                  <span className={`cfg-tag ${c.situacao === "valido" ? "ok" : "warn"}`}>{c.situacao === "valido" ? <><Check className="ic" weight="bold" />Válido</> : c.situacao === "vencendo" ? "Perto de vencer" : "Vencido"}</span>
                </li>
                <li>
                  <span className="sti"><Buildings className="ic" /></span>
                  <span className="stt"><b>CNPJ</b><small>{formatDoc(c.documento) || c.titular} · da empresa</small></span>
                  <span className="cfg-tag ok"><Check className="ic" weight="bold" />Confere</span>
                </li>
                <li>
                  <span className="sti"><LockKey className="ic" /></span>
                  <span className="stt"><b>Tipo</b><small>{c.titular}</small></span>
                  <span className="cfg-tag ok">A1</span>
                </li>
              </ul>
            )}

            <h2 className="cfg-sub">Numeração <small>continue de onde parou no sistema antigo</small></h2>
            {MODELOS.map((m) => (
              <div className="cfg-row3 cfg-serie" key={m.chave}>
                <label className="cfg-fld"><span>Documento</span><input className="cfg-in" value={m.nome} readOnly tabIndex={-1} /></label>
                <label className="cfg-fld"><span>Série</span><input className="cfg-in num" inputMode="numeric" value={series[m.chave].serie} disabled={!podeNumerar} aria-label={`Série da ${m.curto}`} onChange={(e) => mudarSerie(m.chave, m.modelo, digits(e.target.value).slice(0, 3))} data-testid={`cfg-serie-${m.chave}`} /></label>
                <label className="cfg-fld"><span>Próximo número</span><input className="cfg-in num" inputMode="numeric" value={series[m.chave].proximo} disabled={!podeNumerar} aria-label={`Próximo número da ${m.curto}`} onChange={(e) => setDigitado({ ...digitado, [m.chave]: { ...series[m.chave], proximo: digits(e.target.value).slice(0, 9) } })} data-testid={`cfg-proximo-${m.chave}`} /></label>
              </div>
            ))}
            {ctx.status.segmentos.includes("servicos") && <p className="cfg-hint">A numeração da NFS-e fica em <Link to="/fiscal/nfse/configuracoes">configuração da NFS-e</Link>.</p>}

            <div className="cfg-homol">
              <span><b>Nota de teste na homologação</b><small>Ambiente de testes da SEFAZ (roteiro da Bahia). Não vale como nota.</small></span>
              <Button type="button" carregando={rodando} disabled={!valido || !podeRodar} onClick={() => void homologacao.executar(true, salvarNumeracao)} data-testid="cfg-emitir-teste">Emitir teste</Button>
            </div>
            {valido && !podeRodar && <p className="cfg-hint">Pedir a quem administra: emitir o teste precisa das permissões de notas.</p>}
            {checagem && !checagem.pronto && (
              <>
                <ResultadoChecagem checagem={checagem} />
                <p className="cfg-hint"><Link to="/fiscal/auxiliares" search={{ aba: "configuracoes", etapas: 1 } as never}>Completar a configuração fiscal</Link> e voltar aqui.</p>
              </>
            )}
            {(homologacao.erro || homologacao.estado.isError) && <p className="cfg-err" role="alert">{homologacao.erro || "Não foi possível carregar o último teste."}</p>}
            <div aria-live="polite">
              {!rodando && ultimo?.status === "concluido" && (
                <p className="cfg-deu" data-testid="cfg-deu-certo">
                  <span className="bigck"><Check className="ic" weight="bold" /></span>
                  <span>Deu certo ✓<small>{ultimo.simulado ? "Simulação sem valor fiscal" : "Autorizada em homologação"}{protocolo && ` · protocolo ${protocolo}`}</small></span>
                </p>
              )}
              {!rodando && ultimo?.status === "erro" && <p className="cfg-err">O teste parou em «{falhou?.nome}»: {falhou?.motivo}</p>}
            </div>
          </>
        )}
      </Corpo>
      <Rodape ctx={ctx}>
        <span className="grow" />
        <button type="button" className="btn ghost xl" disabled={ctx.ocupado} onClick={() => void ctx.pular()} data-testid="cfg-pular-passo">Ainda não emito notas</button>
        <Button type="button" className="primary xl" carregando={ctx.ocupado} disabled={!c} onClick={() => void ctx.continuar(salvarNumeracao)} data-testid="cfg-continuar">Continuar<Seta /></Button>
      </Rodape>
    </section>
  );
}
