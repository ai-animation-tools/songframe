package app

import (
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// boundServices — типы зарегистрированных Wails-сервисов для проверки их методов.
// Состав сверяется с main.go, включая условную регистрацию нативной проверки.
var boundServices = []any{
	&AppService{}, &ShellService{}, &ProjectService{}, &UpdatesService{}, &NativeService{}, &ComponentsService{},
	&JobsService{}, &TimingService{}, &SourcesService{}, &SavedLooksService{}, &CastService{}, &SchemesService{},
	&ScenarioService{}, &ToolsService{}, &ChecksService{},
	&AgentsService{}, &AIService{}, &VideoReviewService{}, &SpendService{},
	&ScenarioWorkflowService{}, &EnvironmentService{}, &MediaService{}, &ReferenceImagesService{},
	&ProductionService{}, &ProductionWorkflowService{}, &DashboardService{}, &AnimaticService{},
	&PromptLogService{}, &ProjectHistoryService{}, &DerivedShotService{}, &EffectsService{},
	&MontageWindowService{}, &CameraWindowService{}, &MontageService{}, &NativeCheckService{},
}

// hasCollection сообщает, может ли значение типа сериализоваться с null вместо [] или {}.
func hasCollection(t reflect.Type, seen map[reflect.Type]bool) bool {
	if seen[t] {
		return false
	}
	seen[t] = true
	switch t.Kind() {
	case reflect.Slice:
		return true
	case reflect.Map:
		return true
	case reflect.Pointer, reflect.Array:
		return hasCollection(t.Elem(), seen)
	case reflect.Struct:
		for i := 0; i < t.NumField(); i++ {
			if t.Field(i).IsExported() && hasCollection(t.Field(i).Type, seen) {
				return true
			}
		}
	}
	return false
}

// registeredServiceType разрешает аргумент application.NewService: конструктор
// из internal/app, присваивание его результата или переменную с явным типом.
func registeredServiceType(expr ast.Expr, constructors map[string]string) string {
	switch expr := ast.Unparen(expr).(type) {
	case *ast.CallExpr:
		if selector, ok := expr.Fun.(*ast.SelectorExpr); ok {
			if pkg, ok := selector.X.(*ast.Ident); ok && pkg.Name == "shell" {
				return constructors[selector.Sel.Name]
			}
		}
	case *ast.Ident:
		if expr.Obj == nil {
			return ""
		}
		switch decl := expr.Obj.Decl.(type) {
		case *ast.AssignStmt:
			for i, lhs := range decl.Lhs {
				if ident, ok := lhs.(*ast.Ident); ok && ident.Obj == expr.Obj {
					if i < len(decl.Rhs) {
						return registeredServiceType(decl.Rhs[i], constructors)
					}
					return ""
				}
			}
		case *ast.ValueSpec:
			if ptr, ok := decl.Type.(*ast.StarExpr); ok {
				if selector, ok := ptr.X.(*ast.SelectorExpr); ok {
					if pkg, ok := selector.X.(*ast.Ident); ok && pkg.Name == "shell" {
						return selector.Sel.Name
					}
				}
			}
		}
	}
	return ""
}

// checkBoundServices сравнивает набор отражённых типов с вызовами регистрации.
// Неразобранная форма регистрации даёт ошибку у строки main.go, чтобы новый
// сервис не мог тихо выпасть из проверки.
func checkBoundServices(t *testing.T, fset *token.FileSet, constructors map[string]string) {
	t.Helper()
	file, err := parser.ParseFile(fset, "../../main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	registered := map[string]bool{}
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		fun := ast.Unparen(call.Fun)
		if indexed, ok := fun.(*ast.IndexExpr); ok {
			fun = ast.Unparen(indexed.X)
		}
		selector, ok := fun.(*ast.SelectorExpr)
		if !ok || (selector.Sel.Name != "NewService" && selector.Sel.Name != "NewServiceWithOptions") {
			return true
		}
		pkg, ok := selector.X.(*ast.Ident)
		if !ok || pkg.Name != "application" {
			return true
		}
		if len(call.Args) > 0 {
			if name := registeredServiceType(call.Args[0], constructors); name != "" {
				registered[name] = true
				return true
			}
		}
		t.Errorf("%s: не удалось определить тип Wails-сервиса", fset.Position(call.Pos()))
		return true
	})
	for _, service := range boundServices {
		name := reflect.TypeOf(service).Elem().Name()
		if !registered[name] {
			t.Errorf("%s есть в boundServices без регистрации в main.go", name)
		}
		delete(registered, name)
	}
	for name := range registered {
		t.Errorf("%s зарегистрирован в main.go, но отсутствует в boundServices", name)
	}
}

// TestBoundMethodsFillCollections — тест сериализации DTO: каждый экспортируемый
// метод сервиса Wails, результат которого содержит срезы или словари, проводит ответ
// через wire.Fill/wire.Done. Тогда bindings без `| null` у коллекций честны, а UI не
// получает null там, где контракт обещает массив.
func TestBoundMethodsFillCollections(t *testing.T) {
	bodies := map[string]string{}
	constructors := map[string]string{}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			if fn.Recv == nil {
				if strings.HasPrefix(fn.Name.Name, "New") && fn.Type.Results != nil {
					if ptr, ok := fn.Type.Results.List[0].Type.(*ast.StarExpr); ok {
						if name, ok := ptr.X.(*ast.Ident); ok {
							constructors[fn.Name.Name] = name.Name
						}
					}
				}
				continue
			}
			var receiver strings.Builder
			_ = printer.Fprint(&receiver, fset, fn.Recv.List[0].Type)
			var body strings.Builder
			_ = printer.Fprint(&body, fset, fn.Body)
			bodies[strings.TrimPrefix(receiver.String(), "*")+"."+fn.Name.Name] = body.String()
		}
	}
	checkBoundServices(t, fset, constructors)
	for _, service := range boundServices {
		kind := reflect.TypeOf(service)
		for i := 0; i < kind.NumMethod(); i++ {
			method := kind.Method(i)
			if method.Name == "ServiceShutdown" || method.Type.NumOut() == 0 {
				continue
			}
			result := method.Type.Out(0)
			if !hasCollection(result, map[reflect.Type]bool{}) {
				continue
			}
			key := kind.Elem().Name() + "." + method.Name
			body, ok := bodies[key]
			if !ok {
				t.Errorf("%s: тело метода не найдено", key)
				continue
			}
			if !strings.Contains(body, "wire.Fill(") && !strings.Contains(body, "wire.Done(") {
				t.Errorf("%s возвращает %s без wire.Fill/wire.Done", key, result)
			}
		}
	}
}
