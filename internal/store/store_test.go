package store

import (
	"path/filepath"
	"testing"
	"time"
)

func nuevaTienda(t *testing.T) *Store {
	t.Helper()
	s, err := Abrir(filepath.Join(t.TempDir(), "prueba.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Cerrar() })
	return s
}

// debe falla la prueba (vía panic) si err no es nil.
func debe[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestVentaCompleta(t *testing.T) {
	s := nuevaTienda(t)
	coca := debe(s.GuardarProducto(Producto{Codigo: "7501055300075", Nombre: "Coca-Cola 600 ml", Precio: 2200, Costo: 1700, Existencia: 24, Minimo: 6}))
	jamon := debe(s.GuardarProducto(Producto{Nombre: "Jamón de pavo", Precio: 16000, Costo: 11000, Existencia: 2, Granel: true}))

	v := debe(s.RegistrarVenta(VentaNueva{
		Metodo: "efectivo",
		Pago:   20000,
		Items: []ItemNuevo{
			{ProductoID: coca.ID, Cantidad: 2, Precio: 1}, // el precio del cliente se ignora
			{ProductoID: jamon.ID, Cantidad: 0.25},
			{Nombre: "Dulces", Precio: 500, Cantidad: 3},
		},
	}))
	// 2×22 + 0.25×160 + 3×5 = 44 + 40 + 15 = 99
	if v.Total != 9900 || v.Cambio != 10100 {
		t.Fatalf("total=%d cambio=%d", v.Total, v.Cambio)
	}

	c := debe(s.ProductoPorCodigo("7501055300075"))
	if c.Existencia != 22 {
		t.Fatalf("existencia coca = %v, quería 22", c.Existencia)
	}

	r := debe(s.GenerarReporte(v.Fecha[:10], v.Fecha[:10]))
	// costo: 2×17 + 0.25×110 = 34 + 27.5 = 61.50 ; ganancia 99 - 61.50 = 37.50
	if r.Total != 9900 || r.Costo != 6150 || r.Ganancia != 3750 || r.SinCosto != 1500 {
		t.Fatalf("reporte inesperado: %+v", r)
	}
	if len(r.MasVendidos) != 3 || r.MasVendidos[0].Nombre != "Coca-Cola 600 ml" {
		t.Fatalf("más vendidos: %+v", r.MasVendidos)
	}
}

func TestPagoInsuficiente(t *testing.T) {
	s := nuevaTienda(t)
	p := debe(s.GuardarProducto(Producto{Nombre: "Pan", Precio: 1000}))
	_, err := s.RegistrarVenta(VentaNueva{Metodo: "efectivo", Pago: 500, Items: []ItemNuevo{{ProductoID: p.ID, Cantidad: 1}}})
	if err == nil {
		t.Fatal("debió rechazar el pago insuficiente")
	}
	// con tarjeta no importa el pago
	v := debe(s.RegistrarVenta(VentaNueva{Metodo: "tarjeta", Items: []ItemNuevo{{ProductoID: p.ID, Cantidad: 1}}}))
	if v.Pago != 1000 || v.Cambio != 0 {
		t.Fatalf("pago=%d cambio=%d", v.Pago, v.Cambio)
	}
}

func TestCancelarRegresaExistencia(t *testing.T) {
	s := nuevaTienda(t)
	p := debe(s.GuardarProducto(Producto{Nombre: "Sabritas", Precio: 1800, Existencia: 10}))
	v := debe(s.RegistrarVenta(VentaNueva{Metodo: "efectivo", Pago: 5400, Items: []ItemNuevo{{ProductoID: p.ID, Cantidad: 3}}}))
	if err := s.CancelarVenta(v.ID); err != nil {
		t.Fatal(err)
	}
	if p = debe(s.ProductoPorID(p.ID)); p.Existencia != 10 {
		t.Fatalf("existencia = %v, quería 10", p.Existencia)
	}
	if err := s.CancelarVenta(v.ID); err == nil {
		t.Fatal("no debe cancelar dos veces")
	}
	turno := debe(s.TurnoActual())
	if turno.VentasEfectivo != 0 || turno.NumVentas != 0 {
		t.Fatalf("la venta cancelada no debe contar: %+v", turno)
	}
}

func TestCorteDeCaja(t *testing.T) {
	s := nuevaTienda(t)
	debe(s.CambiarFondo(50000)) // $500 de cambio
	p := debe(s.GuardarProducto(Producto{Nombre: "Refresco", Precio: 2000}))
	debe(s.RegistrarVenta(VentaNueva{Metodo: "efectivo", Pago: 10000, Items: []ItemNuevo{{ProductoID: p.ID, Cantidad: 3}}}))
	debe(s.RegistrarVenta(VentaNueva{Metodo: "tarjeta", Items: []ItemNuevo{{ProductoID: p.ID, Cantidad: 1}}}))
	debe(s.RegistrarMovimiento("salida", 15000, "Pago al de la leche"))
	debe(s.RegistrarMovimiento("entrada", 2000, "Cambio"))

	turno := debe(s.TurnoActual())
	// 500 + 60 (efectivo) + 20 - 150 = 430
	if turno.Esperado != 43000 || turno.VentasTarjeta != 2000 {
		t.Fatalf("turno: %+v", turno)
	}

	cerrado := debe(s.HacerCorte(42500, 30000, "faltaron 5"))
	if cerrado.Diferencia != -500 || cerrado.CerradoEn == "" {
		t.Fatalf("corte: %+v", cerrado)
	}
	nuevo := debe(s.TurnoActual())
	if nuevo.ID == cerrado.ID || nuevo.Fondo != 30000 || nuevo.NumVentas != 0 {
		t.Fatalf("turno nuevo: %+v", nuevo)
	}
	cortes := debe(s.CortesAnteriores(10))
	if len(cortes) != 1 || cortes[0].Contado != 42500 {
		t.Fatalf("cortes: %+v", cortes)
	}
}

func TestNoCancelarVentaDeCorteCerrado(t *testing.T) {
	s := nuevaTienda(t)
	p := debe(s.GuardarProducto(Producto{Nombre: "Leche", Precio: 2800}))
	v := debe(s.RegistrarVenta(VentaNueva{Metodo: "tarjeta", Items: []ItemNuevo{{ProductoID: p.ID, Cantidad: 1}}}))
	debe(s.HacerCorte(0, 0, ""))
	if err := s.CancelarVenta(v.ID); err == nil {
		t.Fatal("no debe cancelar ventas de un corte cerrado")
	}
}

func TestCodigoDuplicadoYBusqueda(t *testing.T) {
	s := nuevaTienda(t)
	a := debe(s.GuardarProducto(Producto{Codigo: "123", Nombre: "Frijol negro 1 kg", Precio: 3500}))
	if _, err := s.GuardarProducto(Producto{Codigo: "123", Nombre: "Otro", Precio: 100}); err == nil {
		t.Fatal("debió rechazar código repetido")
	}
	debe(s.GuardarProducto(Producto{Nombre: "Frijol bayo 1 kg", Precio: 3200}))
	debe(s.GuardarProducto(Producto{Nombre: "Arroz 1 kg", Precio: 2800}))

	if r := debe(s.BuscarProductos("frijol kg", 0)); len(r) != 2 {
		t.Fatalf("buscar 'frijol kg': %d resultados", len(r))
	}
	if r := debe(s.BuscarProductos("123", 0)); len(r) != 1 || r[0].ID != a.ID {
		t.Fatalf("buscar por código: %+v", r)
	}
	debe(s.GuardarProducto(Producto{Nombre: "Jamón de PAVO", Precio: 16000}))
	debe(s.GuardarProducto(Producto{Nombre: "Jugo de piña", Precio: 1500}))
	if r := debe(s.BuscarProductos("jamon pavo", 0)); len(r) != 1 {
		t.Fatalf("buscar sin acentos: %+v", r)
	}
	if r := debe(s.BuscarProductos("PIÑA", 0)); len(r) != 1 {
		t.Fatalf("buscar con ñ y mayúsculas: %+v", r)
	}
	if r := debe(s.BuscarProductos("100%", 0)); len(r) != 0 {
		t.Fatalf("el %% debe buscarse literal: %+v", r)
	}

	// al eliminar se libera el código
	if err := s.EliminarProducto(a.ID); err != nil {
		t.Fatal(err)
	}
	debe(s.GuardarProducto(Producto{Codigo: "123", Nombre: "Frijol nuevo", Precio: 3600}))
}

func TestSurtirYPocaExistencia(t *testing.T) {
	s := nuevaTienda(t)
	p := debe(s.GuardarProducto(Producto{Nombre: "Huevo kg", Precio: 4500, Costo: 3500, Existencia: 1, Minimo: 3, Granel: true}))
	if l := debe(s.PocaExistencia()); len(l) != 1 {
		t.Fatalf("poca existencia: %+v", l)
	}
	p = debe(s.Surtir(p.ID, 10, 3800))
	if p.Existencia != 11 || p.Costo != 3800 {
		t.Fatalf("surtir: %+v", p)
	}
	if l := debe(s.PocaExistencia()); len(l) != 0 {
		t.Fatalf("poca existencia después de surtir: %+v", l)
	}
}

func TestReporteRellenaDias(t *testing.T) {
	s := nuevaTienda(t)
	s.ahora = func() time.Time { return time.Date(2026, 12, 10, 18, 30, 0, 0, time.Local) }
	p := debe(s.GuardarProducto(Producto{Nombre: "Tortillas", Precio: 2200}))
	debe(s.RegistrarVenta(VentaNueva{Metodo: "efectivo", Pago: 2200, Items: []ItemNuevo{{ProductoID: p.ID, Cantidad: 1}}}))

	r := debe(s.GenerarReporte("2026-12-08", "2026-12-12"))
	if len(r.PorDia) != 5 || r.PorDia[2].Total != 2200 || r.PorDia[0].Total != 0 {
		t.Fatalf("por día: %+v", r.PorDia)
	}
	if r.Total != 2200 || r.SinCosto != 2200 {
		t.Fatalf("reporte: %+v", r)
	}
}

func TestRespaldoYAjustes(t *testing.T) {
	s := nuevaTienda(t)
	if err := s.GuardarAjustes(Ajustes{NombreTienda: "Abarrotes Lupita", MensajeTicket: "Vuelva pronto"}); err != nil {
		t.Fatal(err)
	}
	destino := filepath.Join(t.TempDir(), "respaldo.db")
	if err := s.Respaldar(destino); err != nil {
		t.Fatal(err)
	}
	copia, err := Abrir(destino)
	if err != nil {
		t.Fatal(err)
	}
	defer copia.Cerrar()
	if a := debe(copia.LeerAjustes()); a.NombreTienda != "Abarrotes Lupita" {
		t.Fatalf("ajustes en respaldo: %+v", a)
	}
}

func TestPesos(t *testing.T) {
	casos := map[int64]string{0: "$0.00", 5: "$0.05", 123456: "$1,234.56", -2050: "-$20.50", 100000000: "$1,000,000.00"}
	for c, quiero := range casos {
		if got := Pesos(c); got != quiero {
			t.Errorf("Pesos(%d) = %s, quería %s", c, got, quiero)
		}
	}
}
