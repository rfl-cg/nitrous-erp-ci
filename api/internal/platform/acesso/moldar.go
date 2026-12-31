package acesso

// O moldador (PERM-17, §13.4): um só caminho que mascara ou zera os campos marcados com `sensivel:"classe"` conforme o modo da pessoa.
// Vale na resposta da API (transformador do Huma) e no resultado das ferramentas do MCP e do Assistente: os services continuam
// trabalhando com o valor inteiro (nota fiscal, e-mail, cálculo) e só quem recebe é que vê menos. O moldador nunca altera o valor
// recebido (copia só o caminho que muda, porque respostas em cache são compartilhadas) e sem restrição não usa reflexão.
//
// O caminho de volta é o Preservar: o que a pessoa não pôde ver não é apagado nem trocado pela máscara quando ela salva o cadastro.

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/pix"
	"nitrous/api/internal/platform/texto"
)

// Nomes dos campos (no JSON) que o moldador preenche, quando o tipo os tem.
const (
	campoOcultos    = "campos_ocultos"
	campoRevelaveis = "campos_revelaveis"
)

// bolinha é o caractere das máscaras; um valor que já o tem não é mascarado de novo (idempotência) e nunca é gravado.
const bolinha = "•"

type campoPlano struct {
	indice []int // caminho no struct (os embutidos ficam achatados)
	nome   string
	classe string // vazio = só desce
	tipo   reflect.Type
}

type planoStruct struct {
	campos              []campoPlano
	ocultos, revelaveis []int
}

type infoTipo struct {
	classes  []string // classes alcançáveis a partir do tipo
	dinamico bool     // há interface no caminho: só o valor diz
}

var planos, infos sync.Map // reflect.Type → *planoStruct / *infoTipo

// nomeJSON devolve o nome do campo no JSON; vazio = não serializa.
func nomeJSON(f reflect.StructField) string {
	n, _, _ := strings.Cut(f.Tag.Get("json"), ",")
	switch {
	case n == "-" || (!f.IsExported() && !f.Anonymous):
		return ""
	case n == "":
		return f.Name
	}
	return n
}

// camposDe achata o struct: os embutidos sem nome no JSON entram no nível de quem os embute, como no encoding/json.
func camposDe(t reflect.Type, prefixo []int, visto map[reflect.Type]bool, ver func(f reflect.StructField, indice []int, nome string)) {
	if visto[t] {
		return
	}
	visto[t] = true
	defer delete(visto, t)
	for i := range t.NumField() {
		f := t.Field(i)
		indice := append(slices.Clip(prefixo), i)
		if tag, _, _ := strings.Cut(f.Tag.Get("json"), ","); f.Anonymous && tag == "" && f.Type.Kind() == reflect.Struct {
			camposDe(f.Type, indice, visto, ver)
			continue
		}
		if nome := nomeJSON(f); nome != "" && f.IsExported() {
			ver(f, indice, nome)
		}
	}
}

func infoDe(t reflect.Type) *infoTipo {
	if v, ok := infos.Load(t); ok {
		return v.(*infoTipo)
	}
	classes := map[string]bool{}
	in := &infoTipo{}
	visto := map[reflect.Type]bool{}
	var andar func(t reflect.Type)
	andar = func(t reflect.Type) {
		switch t.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
			andar(t.Elem())
		case reflect.Interface:
			in.dinamico = true
		case reflect.Struct:
			if visto[t] {
				return
			}
			visto[t] = true
			camposDe(t, nil, map[reflect.Type]bool{}, func(f reflect.StructField, _ []int, _ string) {
				if c := f.Tag.Get("sensivel"); c != "" {
					classes[c] = true
					return
				}
				andar(f.Type)
			})
		}
	}
	andar(t)
	in.classes = slices.Sorted(maps.Keys(classes))
	v, _ := infos.LoadOrStore(t, in)
	return v.(*infoTipo)
}

// alcanca diz se vale a pena descer no tipo com estas restrições.
func alcanca(t reflect.Type, modos map[string]string) bool {
	in := infoDe(t)
	return in.dinamico || slices.ContainsFunc(in.classes, func(c string) bool { _, ok := modos[c]; return ok })
}

func planoDe(t reflect.Type) *planoStruct {
	if v, ok := planos.Load(t); ok {
		return v.(*planoStruct)
	}
	p := &planoStruct{}
	camposDe(t, nil, map[reflect.Type]bool{}, func(f reflect.StructField, indice []int, nome string) {
		texto := f.Type == reflect.TypeFor[[]string]()
		switch {
		case nome == campoOcultos && texto:
			p.ocultos = indice
		case nome == campoRevelaveis && texto:
			p.revelaveis = indice
		default:
			classe := f.Tag.Get("sensivel")
			if in := infoDe(f.Type); classe != "" || in.dinamico || len(in.classes) > 0 {
				p.campos = append(p.campos, campoPlano{indice: indice, nome: nome, classe: classe, tipo: f.Type})
			}
		}
	})
	v, _ := planos.LoadOrStore(t, p)
	return v.(*planoStruct)
}

// Moldar devolve v como o principal do contexto pode vê-lo. Sem restrição de campo (o caso de toda empresa em compat) devolve o próprio v.
func Moldar[T any](ctx context.Context, v T) T {
	modos := authctx.Atual(ctx).Campos
	if len(modos) == 0 {
		return v
	}
	novo, mudou := moldarValor(modos, reflect.ValueOf(&v).Elem())
	if !mudou {
		return v
	}
	out, ok := novo.Interface().(T)
	if !ok {
		return v
	}
	return out
}

// moldarValor devolve a cópia moldada de v e se algo mudou.
func moldarValor(modos map[string]string, v reflect.Value) (reflect.Value, bool) {
	switch v.Kind() {
	case reflect.Interface:
		if v.IsNil() {
			return v, false
		}
		if n, ok := moldarValor(modos, v.Elem()); ok {
			c := reflect.New(v.Type()).Elem()
			c.Set(n)
			return c, true
		}
	case reflect.Pointer:
		if v.IsNil() || !alcanca(v.Type(), modos) {
			return v, false
		}
		if n, ok := moldarValor(modos, v.Elem()); ok {
			c := reflect.New(v.Type().Elem())
			c.Elem().Set(n)
			return c.Convert(v.Type()), true
		}
	case reflect.Slice, reflect.Array:
		if !alcanca(v.Type(), modos) {
			return v, false
		}
		var c reflect.Value
		for i := range v.Len() {
			n, ok := moldarValor(modos, v.Index(i))
			if !ok {
				continue
			}
			if !c.IsValid() {
				if v.Kind() == reflect.Slice {
					c = reflect.MakeSlice(v.Type(), v.Len(), v.Len())
				} else {
					c = reflect.New(v.Type()).Elem()
				}
				reflect.Copy(c, v)
			}
			c.Index(i).Set(n)
		}
		if c.IsValid() {
			return c, true
		}
	case reflect.Map:
		if v.IsNil() || !alcanca(v.Type(), modos) {
			return v, false
		}
		var c reflect.Value
		for it := v.MapRange(); it.Next(); { //rowserr:ok iterador de mapa do reflect, não tem erro
			n, ok := moldarValor(modos, it.Value())
			if !ok {
				continue
			}
			if !c.IsValid() {
				c = reflect.MakeMapWithSize(v.Type(), v.Len())
				for o := v.MapRange(); o.Next(); { //rowserr:ok iterador de mapa do reflect, não tem erro
					c.SetMapIndex(o.Key(), o.Value())
				}
			}
			c.SetMapIndex(it.Key(), n)
		}
		if c.IsValid() {
			return c, true
		}
	case reflect.Struct:
		return moldarStruct(modos, v)
	}
	return v, false
}

func moldarStruct(modos map[string]string, v reflect.Value) (reflect.Value, bool) {
	if !alcanca(v.Type(), modos) {
		return v, false
	}
	p := planoDe(v.Type())
	var c reflect.Value
	gravar := func(indice []int, n reflect.Value) {
		if !c.IsValid() {
			c = reflect.New(v.Type()).Elem()
			c.Set(v)
		}
		if f := c.FieldByIndex(indice); f.CanSet() {
			f.Set(n)
		}
	}
	for _, f := range p.campos {
		atual := v.FieldByIndex(f.indice)
		if f.classe == "" {
			if n, ok := moldarValor(modos, atual); ok {
				gravar(f.indice, n)
			}
			continue
		}
		modo, restrito := modos[f.classe]
		if !restrito || atual.IsZero() {
			continue
		}
		if n, ok := proteger(modo, f.nome, atual); ok {
			gravar(f.indice, n)
		}
	}
	if p.ocultos != nil || p.revelaveis != nil {
		var ocultos, revelaveis []string
		for _, classe := range infoDe(v.Type()).classes {
			switch modos[classe] {
			case CampoOcultar:
				ocultos = append(ocultos, classe)
			case CampoRevelar:
				revelaveis = append(revelaveis, classe)
			}
		}
		if p.ocultos != nil && len(ocultos) > 0 {
			gravar(p.ocultos, reflect.ValueOf(ocultos))
		}
		if p.revelaveis != nil && len(revelaveis) > 0 {
			gravar(p.revelaveis, reflect.ValueOf(revelaveis))
		}
	}
	if c.IsValid() {
		return c, true
	}
	return v, false
}

// proteger devolve o valor do campo no modo: oculto zera; mascarado e «a revelar» mascaram o texto e zeram o que não é texto.
func proteger(modo, nome string, v reflect.Value) (reflect.Value, bool) {
	zero := reflect.Zero(v.Type())
	if modo == CampoOcultar {
		return zero, true
	}
	switch v.Kind() {
	case reflect.String:
		m := Mascarar(nome, v.String())
		return reflect.ValueOf(m).Convert(v.Type()), m != v.String()
	case reflect.Pointer:
		if v.IsNil() {
			return v, false
		}
		n, mudou := proteger(modo, nome, v.Elem())
		if !mudou {
			return v, false
		}
		if n.IsZero() {
			return zero, true
		}
		p := reflect.New(v.Type().Elem())
		p.Elem().Set(n)
		return p.Convert(v.Type()), true
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.String {
			c := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
			for i := range v.Len() {
				c.Index(i).SetString(Mascarar(nome, v.Index(i).String()))
			}
			return c, true
		}
	}
	return zero, true
}

// Mascarado diz se o texto é uma máscara (o que a tela devolve no lugar de um valor que a pessoa não vê).
func Mascarado(v string) bool { return strings.Contains(v, bolinha) }

// Mascarar esconde parte do texto de um campo (o nome no JSON diz o formato). O CNPJ é público e passa inteiro; o CPF mostra o meio
// («•••.456.789-••»); o telefone, o DDD e os quatro últimos; o e-mail, a primeira letra e o domínio. Vazio e já mascarado não mudam.
func Mascarar(campo, v string) string {
	if v == "" || strings.Contains(v, bolinha) {
		return v
	}
	d := br.Digits(v)
	_, _, temArroba := strings.Cut(v, "@")
	switch {
	case strings.HasSuffix(campo, "_url") || strings.HasSuffix(campo, "_link"): // o endereço (wa.me) leva o número inteiro: não se mascara, não vem
		return ""
	case temArroba:
		return texto.MascararEmail(v)
	case strings.Contains(campo, "cpf") || strings.Contains(campo, "documento"):
		switch len(d) {
		case 11:
			return br.MascararCPFCom(d, bolinha)
		case 14:
			return v
		}
		if len(br.DocCNPJ(v)) == 14 { // CNPJ alfanumérico
			return v
		}
	case strings.Contains(campo, "telefone") || strings.Contains(campo, "celular") || strings.Contains(campo, "whatsapp") || campo == "fax" || campo == "valor" || campo == "contato":
		if len(d) >= 8 {
			ddd := ""
			if len(d) >= 10 {
				ddd = "(" + d[len(d)-min(len(d), 11):][:2] + ") "
			}
			return ddd + "•••••-" + d[len(d)-4:]
		}
	case strings.Contains(campo, "pix"):
		if len(v) > 4 {
			return strings.ReplaceAll(pix.MascararChave("", v), "*", bolinha)
		}
	}
	return "••••"
}

// ---- Caminho de volta: salvar sem apagar o que não se vê ----

const msgCampoProtegido = "Este dado está oculto ou mascarado para você: deixe como está ou digite um valor completo."

// Preservar protege o que a pessoa não vê ao salvar: em `novo` (ponteiro para a entrada), cada campo de classe restrita fica com o valor
// de `atual` quando é oculto, vem vazio ou vem igual à máscara. Um valor novo e completo num campo mascarado é aceito. A máscara nunca é
// gravada. Os campos são casados pelo nome no JSON (a entrada e o registro podem ser tipos diferentes) e as listas, pelo «id».
func Preservar(ctx context.Context, novo, atual any) error {
	modos := authctx.Atual(ctx).Campos
	if len(modos) == 0 {
		return nil
	}
	f := apperr.Fields{}
	preservar(modos, reflect.ValueOf(novo), reflect.ValueOf(atual), "", f)
	return f.Err()
}

func semPonteiro(v reflect.Value) reflect.Value {
	for v.IsValid() && (v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface) {
		if v.IsNil() {
			return reflect.Value{}
		}
		v = v.Elem()
	}
	return v
}

func porNome(v reflect.Value) map[string]reflect.Value {
	out := map[string]reflect.Value{}
	if v.IsValid() && v.Kind() == reflect.Struct {
		camposDe(v.Type(), nil, map[reflect.Type]bool{}, func(_ reflect.StructField, indice []int, nome string) {
			out[nome] = v.FieldByIndex(indice)
		})
	}
	return out
}

// textoDe lê um campo de texto (ou ponteiro para texto).
func textoDe(v reflect.Value) (string, bool) {
	v = semPonteiro(v)
	if v.IsValid() && v.Kind() == reflect.String {
		return v.String(), true
	}
	return "", false
}

func atribuir(destino, origem reflect.Value) {
	if !destino.CanSet() {
		return
	}
	switch {
	case !origem.IsValid():
		destino.Set(reflect.Zero(destino.Type()))
	case origem.Type().AssignableTo(destino.Type()):
		destino.Set(origem)
	case destino.Kind() == reflect.Pointer && origem.Type().ConvertibleTo(destino.Type().Elem()):
		p := reflect.New(destino.Type().Elem())
		p.Elem().Set(origem.Convert(destino.Type().Elem()))
		destino.Set(p)
	case origem.Kind() == reflect.Pointer && !origem.IsNil() && origem.Elem().Type().ConvertibleTo(destino.Type()):
		destino.Set(origem.Elem().Convert(destino.Type()))
	}
}

func preservar(modos map[string]string, novo, atual reflect.Value, caminho string, f apperr.Fields) {
	novo, atual = semPonteiro(novo), semPonteiro(atual)
	if !novo.IsValid() {
		return
	}
	switch novo.Kind() {
	case reflect.Slice:
		porID := map[any]reflect.Value{}
		if atual.IsValid() && atual.Kind() == reflect.Slice {
			for i := range atual.Len() {
				if id, ok := porNome(semPonteiro(atual.Index(i)))["id"]; ok && !id.IsZero() {
					porID[id.Interface()] = atual.Index(i)
				}
			}
		}
		for i := range novo.Len() {
			var antigo reflect.Value
			if id, ok := porNome(semPonteiro(novo.Index(i)))["id"]; ok && !id.IsZero() {
				antigo = porID[id.Interface()]
			}
			preservar(modos, novo.Index(i), antigo, caminho+"["+strconv.Itoa(i)+"].", f)
		}
	case reflect.Struct:
		antigos := porNome(atual)
		camposDe(novo.Type(), nil, map[reflect.Type]bool{}, func(campo reflect.StructField, indice []int, nome string) {
			v := novo.FieldByIndex(indice)
			classe := campo.Tag.Get("sensivel")
			antigo, tem := antigos[nome]
			if classe == "" {
				if in := infoDe(campo.Type); len(in.classes) > 0 {
					preservar(modos, v, antigo, caminho+nome+".", f)
				}
				return
			}
			modo, restrito := modos[classe]
			if !restrito {
				return
			}
			texto, ehTexto := textoDe(v)
			if tem {
				velho, _ := textoDe(antigo)
				if modo == CampoOcultar || v.IsZero() || (ehTexto && (texto == "" || texto == Mascarar(nome, velho))) {
					atribuir(v, antigo)
					return
				}
			}
			if ehTexto && strings.Contains(texto, bolinha) {
				f.Add(caminho+nome, msgCampoProtegido)
			}
		})
	}
}

// ---- Leitura de um campo (revelar) e histórico ----

// CampoNoCaminho devolve o texto e a classe do campo sensível no caminho («documento», «contatos.0.valor»).
func CampoNoCaminho(v any, caminho string) (valor, classe string, ok bool) {
	atual := reflect.ValueOf(v)
	partes := strings.Split(caminho, ".")
	for i, parte := range partes {
		atual = semPonteiro(atual)
		if !atual.IsValid() {
			return "", "", false
		}
		if atual.Kind() == reflect.Slice {
			n, err := strconv.Atoi(parte)
			if err != nil || n < 0 || n >= atual.Len() {
				return "", "", false
			}
			atual = atual.Index(n)
			continue
		}
		if atual.Kind() != reflect.Struct {
			return "", "", false
		}
		var achou reflect.Value
		tag := ""
		camposDe(atual.Type(), nil, map[reflect.Type]bool{}, func(f reflect.StructField, indice []int, nome string) {
			if nome == parte {
				achou, tag = atual.FieldByIndex(indice), f.Tag.Get("sensivel")
			}
		})
		if !achou.IsValid() {
			return "", "", false
		}
		if i == len(partes)-1 {
			s, ehTexto := textoDe(achou)
			return s, tag, tag != "" && (ehTexto || achou.IsZero())
		}
		atual = achou
	}
	return "", "", false
}

// NomesProtegidos devolve os nomes (no JSON) dos campos de `T` que a pessoa não pode ver por inteiro: o histórico usa para não contar o
// valor que a tela esconde. Nil sem restrição.
func NomesProtegidos[T any](ctx context.Context) []string {
	modos := authctx.Atual(ctx).Campos
	t := reflect.TypeFor[T]()
	if len(modos) == 0 || t.Kind() != reflect.Struct {
		return nil
	}
	var out []string
	camposDe(t, nil, map[reflect.Type]bool{}, func(f reflect.StructField, _ []int, nome string) {
		if _, ok := modos[f.Tag.Get("sensivel")]; ok {
			out = append(out, nome)
		}
	})
	return out
}

// AnotarSensiveis marca no OpenAPI os campos sensíveis (`x-sensivel: classe`, §13.4): quem gera cliente sabe que o campo pode vir vazio ou
// mascarado. Chamado depois de todas as rotas registradas.
func AnotarSensiveis(api huma.API) {
	reg := api.OpenAPI().Components.Schemas
	for nome, esquema := range reg.Map() {
		t := reg.TypeFromRef("#/components/schemas/" + nome)
		for t != nil && t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		if t == nil || t.Kind() != reflect.Struct {
			continue
		}
		camposDe(t, nil, map[reflect.Type]bool{}, func(f reflect.StructField, _ []int, campo string) {
			classe := f.Tag.Get("sensivel")
			if p := esquema.Properties[campo]; classe != "" && p != nil {
				if p.Extensions == nil {
					p.Extensions = map[string]any{}
				}
				p.Extensions["x-sensivel"] = classe
			}
		})
	}
}
