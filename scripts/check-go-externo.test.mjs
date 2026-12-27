// Testa o scripts/check-go-externo.mjs com código Go sintético bom e ruim. Rode: node --test scripts/check-go-externo.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { analisar as analisarTudo, clientesSemRedirecionamento, instrucoes } from "./check-go-externo.mjs";

// Os testes das regras antigas (teto sem +1, decodificador, pausa, redirecionamento) desligam só a regra DUP-167 (`semLeituraDireta`),
// sem fingir que o fixture é de platform/rede ou httpapi (`leitura`): as demais regras valem como num serviço de domínio.
// O `+1` com qualquer leitor é coberto nos testes próprios do fim do arquivo.
const analisar = (fonte, opcoes = {}) => analisarTudo(fonte, { semLeituraDireta: true, ...opcoes });

test("código bom passa: teto, espera com contexto, comentário", () => {
  assert.deepEqual(analisar(`err := rede.LerJSON(res.Body, limite, &out)`), []);
  assert.deepEqual(analisar(`b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20+1))`), []);
  assert.deepEqual(analisar(`if err := espera.Dormir(ctx, d); err != nil {`), []);
  assert.deepEqual(analisar(`// antes: time.Sleep(d)\nx := 1 // json.NewDecoder(res.Body)`), []);
});

test("decodificador, leitura e pausa sem teto reprovam, com a linha certa", () => {
  const a = analisar("x := 1\nerr := json.NewDecoder(res.Body).Decode(&out)");
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 2);
  assert.equal(analisar(`xml.NewDecoder(resp.Body).Decode(&v)`).length, 1);
  assert.equal(analisar(`json.NewDecoder(r.Body).Decode(&in)`).length, 1); // qualquer identificador, não só res/resp
  assert.equal(analisar(`b, _ := io.ReadAll(rsp.Body)`).length, 1);
  assert.equal(analisar(`b, _ := io.ReadAll(res.Body)`).length, 1);
  assert.equal(analisar(`\t\ttime.Sleep(d)`).length, 1);
});

test("ROB-41: io.ReadAll(io.LimitReader(x.Body, n)) sem +1 reprova; com +1, rede.LerCorpo e servidor falso passam", () => {
  const a = analisar("x := 1\nb, err := io.ReadAll(io.LimitReader(resp.Body, limiteCorpo))");
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 2);
  assert.match(a[0].dica, /rede\.LerCorpo/);
  assert.equal(analisar(`raw, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))`).length, 1);
  assert.equal(analisar(`b, err := io.ReadAll(io.LimitReader(res.Body, 2 << 20))`).length, 1);
  assert.equal(analisar(`b, err := io.ReadAll(io.LimitReader(res.Body, max+10))`).length, 1); // termina em +10, não em +1
  assert.deepEqual(analisar(`b, err := io.ReadAll(io.LimitReader(res.Body, maxResp+1))`), []);
  assert.deepEqual(analisar(`b, err := io.ReadAll(io.LimitReader(res.Body, 8*1024*1024 + 1))`), []);
  assert.deepEqual(analisar(`b, err := io.ReadAll(io.LimitReader(rc, limite))`), []); // não é corpo HTTP
  assert.deepEqual(analisar(`b, err := rede.LerCorpo(resp.Body, limiteCorpo)`), []);
  assert.deepEqual(analisar(`raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<19))`, { falso: true }), []);
  assert.equal(analisar(`b, _ := io.ReadAll(r.Body)`, { falso: true }).length, 1); // as outras regras valem no falso
});

test("ROB-43: decodificador com io.LimitReader(x.Body, n) sem +1 reprova; com +1, rede.LerJSON e servidor falso passam", () => {
  const a = analisar("x := 1\nif err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&doc); err != nil {");
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 2);
  assert.match(a[0].dica, /rede\.LerJSON/);
  assert.equal(analisar(`xml.NewDecoder(io.LimitReader(resp.Body, limite)).Decode(&v)`).length, 1);
  assert.equal(analisar(`json.NewDecoder(io.LimitReader(r.Body, int64(n))).Decode(&in)`).length, 1); // um nível de parênteses no teto
  assert.deepEqual(analisar(`json.NewDecoder(io.LimitReader(res.Body, 1<<20+1)).Decode(&doc)`), []);
  assert.deepEqual(analisar(`json.NewDecoder(io.LimitReader(rc, 1<<20)).Decode(&doc)`), []); // não é corpo HTTP
  assert.deepEqual(analisar(`json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in)`, { falso: true }), []);
  // dois na mesma linha: basta um sem +1
  assert.equal(analisar(`a, _ := io.ReadAll(io.LimitReader(x.Body, n+1)); b, _ := io.ReadAll(io.LimitReader(y.Body, n))`).length, 1);
});

test("ROB-43: chamada quebrada em várias linhas é vista inteira, com a linha da abertura", () => {
  const tres = analisar("x := 1\nb, err := io.ReadAll(\n\tio.LimitReader(res.Body, limite),\n)\ny := 2");
  assert.equal(tres.length, 1);
  assert.equal(tres[0].linha, 2);
  const dec = analisar("err := json.NewDecoder(io.LimitReader(\n\tres.Body,\n\t4<<20,\n)).Decode(&cs)");
  assert.equal(dec.length, 1);
  assert.equal(dec[0].linha, 1);
  assert.deepEqual(analisar("b, err := io.ReadAll(\n\tio.LimitReader(res.Body, limite+1), // com o byte a mais\n)"), []);
  assert.equal(analisar("b, _ := io.ReadAll(\n\tres.Body,\n)").length, 1);
  assert.equal(analisar("x := 1\n\ttime.Sleep(\n\t\td,\n\t)")[0].linha, 2);
});

test("instruções: comentário, texto e crase não confundem os parênteses nem as linhas", () => {
  const fonte = [
    "q := `SELECT f(x`", // parêntese aberto dentro de crase não junta a linha seguinte
    "s := \"(\" + ')'", // nem dentro de aspas ou runa
    "/* bloco (",
    "   com parêntese */ y := 1",
    "z := g( // abre (",
    "\t1,",
    ")",
    "w := `a",
    "b(`",
  ].join("\n");
  assert.deepEqual(
    instrucoes(fonte).map((i) => [i.linha, i.texto.replace(/\s+/g, " ").trim()]),
    [[1, "q := `SELECT f(x`"], [2, "s := \"(\" + ')'"], [4, "y := 1"], [5, "z := g( 1, )"], [8, "w := `a b(`"]],
  );
  assert.deepEqual(analisar("// time.Sleep(d)\n/* io.ReadAll(res.Body) */\nmsg := \"http://x\" // json.NewDecoder(res.Body)"), []);
});

test("DUP-101: http.ErrUseLastResponse fora de platform/rede reprova; rede.SemRedirecionar passa", () => {
  const a = analisar("x := 1\ncli := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}");
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 2);
  assert.match(a[0].dica, /rede\.SemRedirecionar/);
  assert.equal(analisar("return http.ErrUseLastResponse", { falso: true }).length, 1); // vale também no servidor falso
  assert.deepEqual(analisar("func SemRedirecionar(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }", { rede: true }), []);
  assert.deepEqual(analisar("cli := &http.Client{CheckRedirect: rede.SemRedirecionar}"), []);
});

test("QUAL-16: closure passada como argumento não vira uma instrução só; cada ocorrência conta na sua linha", () => {
  const wg = analisar("x := 1\nwg.Go(func() {\n\ttime.Sleep(d)\n\ttime.Sleep(d)\n})");
  assert.deepEqual(wg.map((a) => a.linha), [3, 4]);
  const cleanup = analisar("t.Cleanup(func() {\n\tb, _ := io.ReadAll(res.Body)\n\t_ = b\n})\ngo func() {\n\ttime.Sleep(d)\n}()");
  assert.deepEqual(cleanup.map((a) => a.linha), [2, 6]);
  assert.equal(analisar("time.Sleep(d); time.Sleep(d)").length, 2); // duas na mesma linha contam duas
  // dentro da closure, a chamada quebrada em parênteses continua inteira e na linha da abertura
  assert.deepEqual(analisar("f(func() {\n\tb, _ := io.ReadAll(\n\t\tres.Body,\n\t)\n})").map((a) => a.linha), [2]);
  assert.deepEqual(
    instrucoes("t.Run(\"a\", func(t *testing.T) {\n\tx := g(\n\t\t1,\n\t)\n})").map((i) => [i.linha, i.texto.replace(/\s+/g, " ").trim()]),
    [[1, "t.Run(\"a\", func(t *testing.T) {"], [2, "x := g( 1, )"], [5, "})"]],
  );
});

test("QUAL-16: teto lido por parênteses balanceados: (n+1) passa; int64(min(a, b)) sem +1 reprova, com +1 passa", () => {
  assert.deepEqual(analisar(`b, err := io.ReadAll(io.LimitReader(res.Body, (n+1)))`), []);
  assert.deepEqual(analisar(`json.NewDecoder(io.LimitReader(res.Body, ((n + 1)))).Decode(&v)`), []);
  assert.equal(analisar(`b, err := io.ReadAll(io.LimitReader(res.Body, int64(min(a, b))))`).length, 1);
  assert.deepEqual(analisar(`b, err := io.ReadAll(io.LimitReader(res.Body, int64(min(a, b))+1))`), []);
  assert.deepEqual(analisar(`b, err := io.ReadAll(io.LimitReader(res.Body, int64(n+1)))`), []); // conversão que embrulha o teto
  assert.equal(analisar(`b, err := io.ReadAll(io.LimitReader(res.Body, int64(min(a, b+1))))`).length, 1); // o +1 é só de um lado
  assert.equal(analisar(`b, err := io.ReadAll(io.LimitReader(res.Body, (n+1)*2))`).length, 1);
});

test("QUAL-16: padrão dentro de texto entre aspas, runa ou crase não reprova", () => {
  assert.deepEqual(analisar(`slog.Info("troque io.ReadAll(res.Body)")`), []);
  assert.deepEqual(analisar(`const dica = "time.Sleep("`), []);
  assert.deepEqual(analisar(`msg := "json.NewDecoder(res.Body) e \\"io.ReadAll(r.Body)\\""`), []);
  assert.deepEqual(analisar("doc := `\ntime.Sleep(d)\nio.ReadAll(io.LimitReader(res.Body, n))\n`"), []);
  assert.deepEqual(analisar(`b, _ := io.ReadAll(io.LimitReader(res.Body, f(")")+1))`), []); // parêntese em texto não conta no teto
  assert.equal(analisar(`log.Print("x"); time.Sleep(d)`).length, 1); // o código fora do texto continua visto
  const [i] = instrucoes(`s := "a(b"`);
  assert.equal(i.texto, `s := "a(b"`); // o relatório mostra o texto original
  assert.equal(i.codigo, `s := "   "`);
});

test("QUAL-16: teto com chave aberta entre linhas (literal, closure) reprova; seletor quebrado depois do ponto é visto inteiro", () => {
  assert.equal(analisar("b, _ := io.ReadAll(io.LimitReader(res.Body, limiteDe(Config{\n\tMax: n,\n})))").length, 1);
  assert.equal(analisar("b, _ := io.ReadAll(io.LimitReader(res.Body, func() int64 {\n\treturn n\n}()))").length, 1);
  const sel = analisar("x := 1\nb, _ := io.\n\tReadAll(res.Body)");
  assert.deepEqual(sel.map((a) => a.linha), [2]);
  assert.equal(analisar("json. // decodifica\n\n\tNewDecoder(res.Body).Decode(&v)").length, 1);
  assert.equal(analisar("cli := rede.Cliente().\n\tComTeto(n)\ntime.Sleep(d)")[0].linha, 3); // a linha seguinte ao seletor fecha normal
  assert.deepEqual(analisar("b, err := rede.\n\tLerCorpo(res.Body, limite)"), []);
});

test("DUP-167: io.ReadAll(io.LimitReader(x, n+1)) com qualquer leitor reprova fora de platform/rede e httpapi; rede.LerCorpo, falso e // leitura-direta passam", () => {
  const a = analisarTudo("x := 1\nb, err := io.ReadAll(io.LimitReader(zr, MaxBytes+1))");
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 2);
  assert.match(a[0].dica, /rede\.LerCorpo/);
  assert.equal(analisarTudo(`b, err := io.ReadAll(io.LimitReader(res.Body, maxResp+1))`).length, 1);
  assert.equal(analisarTudo(`out, err := io.ReadAll(io.LimitReader(ctx.BodyReader(), limite+1))`).length, 1);
  assert.equal(analisarTudo(`b, err := io.ReadAll(io.LimitReader(rc, int64(notas.MaxTamanhoXML)+1))`).length, 1);
  assert.equal(analisarTudo("b, err := io.ReadAll(\n\tio.LimitReader(\n\t\tr,\n\t\tlimite+1,\n\t),\n)").length, 1);
  assert.deepEqual(analisarTudo(`b, err := rede.LerCorpo(zr, MaxBytes)`), []);
  assert.deepEqual(analisarTudo(`b, err := io.ReadAll(io.LimitReader(zr, MaxBytes))`), []); // sem +1 e fora do corpo HTTP: não é desta regra
  assert.deepEqual(analisarTudo(`b, err := io.ReadAll(io.LimitReader(r, max+1))`, { rede: true }), []); // a implementação
  assert.deepEqual(analisarTudo(`b, err := io.ReadAll(io.LimitReader(f, max+1))`, { leitura: true }), []); // platform/httpapi
  assert.deepEqual(analisarTudo(`b, err := io.ReadAll(io.LimitReader(r.Body, 16<<20+1))`, { falso: true }), []);
  assert.deepEqual(analisarTudo("// leitura-direta: corpo da requisição\nb, err := io.ReadAll(io.LimitReader(r, n+1))"), []);
  assert.deepEqual(analisarTudo(`b, err := io.ReadAll(io.LimitReader(r, n+1)) // leitura-direta: prazo vira 408`), []);
  assert.equal(analisarTudo("// leitura-direta:\nb, err := io.ReadAll(io.LimitReader(r, n+1))").length, 1); // sem motivo não vale
  assert.equal(analisarTudo("// leitura-direta: motivo\n\nb, err := io.ReadAll(io.LimitReader(r, n+1))").length, 1); // só a linha de cima
  assert.equal(analisarTudo(`// io.ReadAll(io.LimitReader(r, n+1))\nx := "io.ReadAll(io.LimitReader(r, n+1))"`).length, 0); // comentário e texto
});

test("QUAL-36: a mesma leitura com +1 reprova em serviço de domínio (leitura: false) e passa em platform/rede e httpapi", () => {
  const fonte = "b, err := io.ReadAll(io.LimitReader(x, n+1))";
  assert.equal(analisarTudo(fonte, { leitura: false }).length, 1);
  assert.equal(analisarTudo(fonte, { leitura: true }).length, 0); // platform/httpapi (o caminho decide `leitura`)
  assert.equal(analisarTudo(fonte, { rede: true, leitura: true }).length, 0); // platform/rede
  assert.equal(analisarTudo(fonte, { semLeituraDireta: true }).length, 0); // só a regra DUP-167 desligada
  assert.equal(analisar("time.Sleep(d)").length, 1); // o resto das regras segue valendo com a opção
});

test("SEG-31: http.Client{…} sem CheckRedirect reprova; com CheckRedirect (mesma linha ou linha de baixo) e redirect-ok com motivo passam", () => {
  const a = analisar("x := 1\nc := &http.Client{Timeout: 5 * time.Second}");
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 2);
  assert.match(a[0].dica, /rede\.SemRedirecionar/);
  assert.equal(analisar(`var cli = http.Client{Timeout: time.Second}`).length, 1); // sem &
  assert.equal(analisar(`resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)`).length, 1);
  assert.deepEqual(analisar(`c := &http.Client{Timeout: 5 * time.Second, CheckRedirect: rede.SemRedirecionar}`), []);
  assert.deepEqual(analisar("c := &http.Client{\n\tTransport: tr,\n\tTimeout:   limite,\n\tCheckRedirect: rede.SemRedirecionar,\n}"), []);
  assert.equal(analisar("c := &http.Client{\n\tTransport: tr,\n\tTimeout:   limite,\n}").length, 1); // Transport próprio não basta
  assert.equal(analisar("c := &http.Client{Transport: &http.Transport{}}").length, 1);
  assert.deepEqual(analisar(`c := &http.Client{Timeout: time.Second} // redirect-ok: ViaCEP responde 3xx no uso normal`), []);
  assert.deepEqual(analisar("// redirect-ok: Nominatim responde 3xx no uso normal\nc := &http.Client{Timeout: time.Second}"), []);
  assert.equal(analisar("c := &http.Client{Timeout: time.Second} // redirect-ok:").length, 1); // o motivo é obrigatório
  assert.equal(analisar("// redirect-ok\nc := &http.Client{Timeout: time.Second}").length, 1);
  assert.equal(analisar("// redirect-ok: motivo\nx := 1\nc := &http.Client{Timeout: time.Second}").length, 1); // a marca só vale na linha ou na de cima
  assert.deepEqual(analisar(`c := &http.Client{Timeout: time.Second}`, { falso: true }), []); // servidor falso fica de fora
  assert.deepEqual(analisar(`c := &http.Client{Timeout: time.Second}`, { rede: true }), []);
  assert.deepEqual(analisar(`// c := &http.Client{Timeout: time.Second}\nx := "&http.Client{}"`), []); // comentário e texto não contam
});

test("SEG-31: clientesSemRedirecionamento separa os marcados (que contam no teto) dos que reprovam", () => {
  const c = clientesSemRedirecionamento("// redirect-ok: motivo\na := &http.Client{Timeout: 1}\nb := &http.Client{Timeout: 2}\nc := &http.Client{CheckRedirect: rede.SemRedirecionar}");
  assert.deepEqual(c.map((x) => [x.linha, x.marcado]), [[2, true], [3, false]]);
});
