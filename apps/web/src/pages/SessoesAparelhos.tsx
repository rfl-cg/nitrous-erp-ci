import "./seguranca.css";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { fmtDataHoraAno2 } from "../lib/datas";
import { msgErro } from "../lib/erro";
import { api } from "../lib/session";
import type { Schemas } from "@nitrous/api-client";
import { ErroCarregar } from "../ui/ErroCarregar";
import { Field, Input, InputInteiro, Modal, Select, Spinner, Switch, useToast } from "../ui/ui";
import { useAcaoUnica } from "../ui/useAcaoUnica";
import { usePerguntaNoCelular } from "./secoesNoCelular";

// PERM-20: a regra de sessão por grupo (Segurança › Regras de sessão) e os aparelhos e sessões de outra pessoa (Grupos › Pessoas).

type Regra = Schemas["RegraSessaoGrupo"];

export function RegrasSessao() {
  const toast = useToast();
  const qc = useQueryClient();
  const q = useQuery({ queryKey: ["regras-sessao"], queryFn: () => api.call(api.client.GET("/configuracoes/sessoes")) });
  const [regras, setRegras] = useState<Regra[]>([]);
  const [erro, setErro] = useState("");
  const pergunta = usePerguntaNoCelular();
  useEffect(() => {
    if (q.data) setRegras(q.data.grupos ?? []);
  }, [q.data]);
  const alterar = (id: string, parcial: Partial<Regra>) => setRegras((l) => l.map((x) => (x.grupo_id === id ? { ...x, ...parcial } : x)));
  const { executar: salvar, ocupado } = useAcaoUnica(async () => {
    const mudados = regras.filter((r) => JSON.stringify(r) !== JSON.stringify(q.data?.grupos?.find((g) => g.grupo_id === r.grupo_id))).map((r) => r.grupo);
    if (!(await pergunta.perguntar("Alterar as regras de sessão?", `A alteração vale para as pessoas ${mudados.length ? `dos grupos: ${mudados.join(", ")}` : "dos grupos de acesso"}.`, "Alterar regras"))) return;
    setErro("");
    try {
      const corpo = regras.map(({ grupo: _nome, ...r }) => r);
      qc.setQueryData(["regras-sessao"], await api.call(api.client.PUT("/configuracoes/sessoes", { body: { grupos: corpo } })));
      toast("Regras de sessão salvas.");
    } catch (e) {
      setErro(msgErro(e, "Não foi possível salvar as regras de sessão."));
    }
  });
  if (q.isPending) return <Spinner />;
  if (!q.data) return <ErroCarregar q={q} oque="as regras de sessão" />;
  return (
    <div data-testid="regras-sessao">
      {pergunta.node}
      <p className="muted seg-intro">
        Por grupo de acesso: quantas sessões cada pessoa pode ter abertas e se um aparelho novo precisa ser confiável para alterar dados. Usuários com acesso total nunca são recusados nem limitados a somente leitura.
      </p>
      {!q.data.em_vigor && (
        <p className="seg-aviso" role="status" data-testid="regras-sessao-modo">
          {q.data.modo === "sombra" ? "Em modo sombra: as regras apenas registram o que alterariam." : "Estas regras ainda não são aplicadas: o controle de acesso de Configurações está em modo compatível."} É possível configurá-las antecipadamente.
        </p>
      )}
      {regras.map((r) => (
        <section key={r.grupo_id} className="seg-card" aria-label={r.grupo} data-testid={`regra-${r.grupo}`}>
          <h3>{r.grupo}</h3>
          <div className="seg-regra">
            <Field label="Máximo de sessões" hint="0 = sem limite">
              <InputInteiro value={r.sessoes_max} min={0} max={50} vazio={0} onChange={(v) => alterar(r.grupo_id, { sessoes_max: v ?? 0 })} />
            </Field>
            {r.sessoes_max > 0 && (
              <Field label="Ao exceder o limite">
                <Select
                  value={r.ao_exceder ?? "encerrar_antiga"}
                  onChange={(e) => alterar(r.grupo_id, { ao_exceder: e.target.value as Regra["ao_exceder"] })}
                  options={[{ value: "encerrar_antiga", label: "Encerrar a sessão inativa há mais tempo" }, { value: "recusar", label: "Recusar o novo acesso" }]}
                />
              </Field>
            )}
          </div>
          <div className="toggle-row">
            <div>
              <b>Exigir aparelho confiável</b>
              <small>Em um aparelho novo, a pessoa apenas consulta até que ele seja marcado como confiável.</small>
            </div>
            <Switch checked={r.exige_confiavel} onChange={(v) => alterar(r.grupo_id, { exige_confiavel: v })} label={`Exigir aparelho confiável: ${r.grupo}`} />
          </div>
          {r.exige_confiavel && (
            <div className="toggle-row">
              <div>
                <b>A própria pessoa pode confirmar</b>
                <small>Com o código da verificação em duas etapas. Desativado, somente o administrador pode confiar.</small>
              </div>
              <Switch checked={r.confiar_com_2fa} onChange={(v) => alterar(r.grupo_id, { confiar_com_2fa: v })} label={`A própria pessoa pode confirmar: ${r.grupo}`} />
            </div>
          )}
        </section>
      ))}
      {erro && <div className="seg-erro" role="alert">{erro}</div>}
      <div className="seg-rodape">
        <button className="btn primary" type="button" onClick={salvar} disabled={ocupado} aria-busy={ocupado} data-testid="regras-sessao-salvar">Salvar regras</button>
      </div>
    </div>
  );
}

type Pedido = { titulo: string; acao: string; enviar: (motivo: string) => Promise<unknown>; feito: string };

export function SessoesPessoa({ id, nome }: { id: string; nome: string }) {
  const toast = useToast();
  const pergunta = usePerguntaNoCelular();
  const qc = useQueryClient();
  // staleTime 0: quem reabre a pessoa vê as sessões de agora, não as de segundos atrás (é tela de segurança)
  const sessoes = useQuery({ queryKey: ["sessoes-pessoa", id], staleTime: 0, queryFn: () => api.call(api.client.GET("/usuarios/{id}/sessoes", { params: { path: { id } } })) });
  const aparelhos = useQuery({ queryKey: ["aparelhos-pessoa", id], staleTime: 0, queryFn: () => api.call(api.client.GET("/usuarios/{id}/aparelhos", { params: { path: { id } } })) });
  const [pedido, setPedido] = useState<Pedido | null>(null);
  const [motivo, setMotivo] = useState("");
  const [erro, setErro] = useState("");
  const [ocupada, setOcupada] = useState(false);

  async function fazer(acao: () => Promise<unknown>, feito: string) {
    setErro("");
    setOcupada(true);
    try {
      await acao();
      toast(feito);
      setPedido(null);
      await Promise.all([qc.invalidateQueries({ queryKey: ["sessoes-pessoa", id] }), qc.invalidateQueries({ queryKey: ["aparelhos-pessoa", id] })]);
    } catch (e) {
      setErro(msgErro(e, "Não foi possível concluir."));
    } finally {
      setOcupada(false);
    }
  }
  // confiar e desbloquear devolvem o acesso: no celular perguntam antes (encerrar e bloquear já pedem o motivo)
  const liberar = async (titulo: string, texto: string, botao: string, acao: () => Promise<unknown>, feito: string) => {
    if (await pergunta.perguntar(titulo, texto, botao)) await fazer(acao, feito);
  };
  const pedir = (p: Pedido) => {
    setMotivo("");
    setErro("");
    setPedido(p);
  };
  const lista = sessoes.data?.itens ?? [];
  return (
    <section className="ap-bloco seguranca" aria-label="Sessões e aparelhos" data-testid="ap-sessoes">
      <h3>Sessões e aparelhos</h3>
      <p className="muted seg-intro">Encerrar interrompe o acesso imediatamente. Bloquear um aparelho também recusa a próxima entrada por ele.</p>
      {sessoes.isPending || aparelhos.isPending ? <Spinner /> : !sessoes.data ? <ErroCarregar q={sessoes} oque="as sessões" /> : !aparelhos.data ? <ErroCarregar q={aparelhos} oque="os aparelhos" /> : (
        <>
          <ul className="seg-sessoes">
            {lista.map((x) => (
              <li key={x.id} className="seg-sessao" data-testid="ap-sessao">
                <div className="seg-sessao-txt">
                  <b>{x.aparelho}</b>
                  <small className="muted">{x.rede ? `Rede ${x.rede} · ` : ""}último uso {fmtDataHoraAno2(x.ultimo_uso_em)}</small>
                </div>
                <button className="btn" type="button" disabled={ocupada} aria-label={`Encerrar a sessão de ${x.aparelho}`}
                  onClick={() => pedir({ titulo: `Encerrar a sessão de ${x.aparelho}`, acao: "Encerrar", feito: "Sessão encerrada.",
                    enviar: (m) => api.call(api.client.POST("/usuarios/{id}/sessoes/{sessao_id}/encerrar", { params: { path: { id, sessao_id: x.id } }, body: { motivo: m } })) })}>
                  Encerrar
                </button>
              </li>
            ))}
          </ul>
          {lista.length === 0 && <p className="muted">Nenhuma sessão aberta.</p>}
          {lista.length > 0 && (
            <div className="seg-rodape">
              <button className="btn danger" type="button" disabled={ocupada}
                onClick={() => pedir({ titulo: "Encerrar todas as sessões", acao: "Encerrar todas", feito: "Sessões encerradas.",
                  enviar: (m) => api.call(api.client.POST("/usuarios/{id}/sessoes/encerrar-todas", { params: { path: { id } }, body: { motivo: m } })) })}>
                Encerrar todas
              </button>
            </div>
          )}
          <ul className="seg-sessoes">
            {(aparelhos.data.itens ?? []).map((a) => (
              <li key={a.id} className="seg-sessao" data-testid="ap-aparelho">
                <div className="seg-sessao-txt">
                  <b>
                    {a.aparelho}
                    {a.confiavel && <span className="status s-ok seg-atual">Confiável</span>}
                    {a.bloqueado_em && <span className="status s-cancel seg-atual">Bloqueado</span>}
                  </b>
                  <small className="muted">
                    {a.rede ? `Rede ${a.rede} · ` : ""}último uso {fmtDataHoraAno2(a.ultimo_uso_em)}
                    {a.motivo_bloqueio ? ` · ${a.motivo_bloqueio}` : ""}
                  </small>
                </div>
                {a.bloqueado_em ? (
                  <button className="btn" type="button" disabled={ocupada} aria-label={`Desbloquear ${a.aparelho}`}
                    onClick={() => void liberar("Desbloquear o aparelho?", `${nome} volta a poder entrar por ${a.aparelho}.`, "Desbloquear aparelho", () => api.call(api.client.POST("/usuarios/{id}/aparelhos/{aparelho_id}/desbloquear", { params: { path: { id, aparelho_id: a.id } } })), "Aparelho desbloqueado.")}>
                    Desbloquear
                  </button>
                ) : (
                  <>
                    <button className="btn" type="button" disabled={ocupada} aria-label={`${a.confiavel ? "Retirar a confiança de" : "Confiar em"} ${a.aparelho}`}
                      onClick={() => void liberar(a.confiavel ? "Retirar a confiança do aparelho?" : "Confiar neste aparelho?", a.confiavel ? `${nome} deixa de alterar dados por ${a.aparelho}, se o grupo exigir aparelho confiável.` : `${nome} passa a alterar dados por ${a.aparelho}.`, a.confiavel ? "Retirar confiança" : "Confiar no aparelho", () => api.call(api.client.POST("/usuarios/{id}/aparelhos/{aparelho_id}/confiar", { params: { path: { id, aparelho_id: a.id } }, body: { confiavel: !a.confiavel } })), a.confiavel ? "Confiança retirada." : "Aparelho confiável.")}>
                      {a.confiavel ? "Retirar confiança" : "Confiar"}
                    </button>
                    <button className="btn danger" type="button" disabled={ocupada} aria-label={`Bloquear ${a.aparelho}`}
                      onClick={() => pedir({ titulo: `Bloquear ${a.aparelho}`, acao: "Bloquear", feito: "Aparelho bloqueado.",
                        enviar: (m) => api.call(api.client.POST("/usuarios/{id}/aparelhos/{aparelho_id}/bloquear", { params: { path: { id, aparelho_id: a.id } }, body: { motivo: m } })) })}>
                      Bloquear
                    </button>
                  </>
                )}
              </li>
            ))}
          </ul>
        </>
      )}
      {erro && !pedido && <div className="seg-erro" role="alert">{erro}</div>}
      {pergunta.node}
      <Modal open={!!pedido} onClose={() => setPedido(null)} title={pedido?.titulo ?? ""}
        footer={
          <>
            <button className="btn" type="button" onClick={() => setPedido(null)}>Cancelar</button>
            <button className="btn danger" type="button" disabled={ocupada || motivo.trim().length < 3}
              onClick={() => pedido && void fazer(() => pedido.enviar(motivo.trim()), pedido.feito)}>
              {pedido?.acao}
            </button>
          </>
        }>
        <Field label="Motivo" req hint="Fica registrado na auditoria">
          <Input value={motivo} maxLength={500} onChange={(e) => setMotivo(e.target.value)} data-testid="ap-sessao-motivo" />
        </Field>
        {erro && <div className="seg-erro" role="alert">{erro}</div>}
      </Modal>
    </section>
  );
}
