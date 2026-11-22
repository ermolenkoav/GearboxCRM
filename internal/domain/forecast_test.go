package domain

import "testing"

func TestForecastByRateAndPurchase(t *testing.T) {
	asOf := d("2026-11-22")
	// spec: за 365 дней списано 40 поршней, остаток 5, минимум 3, горизонт 6 → 18
	cs := []Consumption{{On: d("2025-11-01"), Qty: QtyOf(7)}} // старше года — не в счёт
	for i := range 40 {
		cs = append(cs, Consumption{On: d("2026-01-01").AddDate(0, 0, i*7), Qty: QtyOf(1)})
	}
	f := Forecast{}
	f.ByRate, f.HasRate = ForecastByRate(cs, asOf)
	f.Combine(6, QtyOf(3), QtyOf(5))
	if !f.HasRate || f.ByRate != QtyOf(40) || f.ToPurchase != QtyOf(18) {
		t.Fatalf("%+v", f)
	}
	// spec: впервые списана 20 дней назад → мало данных
	if _, ok := ForecastByRate([]Consumption{{On: d("2026-11-02"), Qty: QtyOf(1)}}, asOf); ok {
		t.Fatal("short history must be 'not enough data'")
	}
	// 90 дней истории, 9 шт → 36.5 в год
	q, ok := ForecastByRate([]Consumption{{On: d("2026-08-24"), Qty: QtyOf(9)}}, asOf)
	if !ok || q != 36500 {
		t.Fatalf("extrapolated %d %v", q, ok)
	}
}

func TestForecastByWear(t *testing.T) {
	// медиана ресурса 20 000; два привода стреляют 30 000 и 10 000 в год → 2 замены
	q, ok := ForecastByWear([]int64{15000, 20000, 40000}, []int64{30000, 10000}, QtyOf(1))
	if !ok || q != QtyOf(2) {
		t.Fatalf("%d %v", q, ok)
	}
	if _, ok := ForecastByWear([]int64{1, 2}, []int64{1}, QtyOf(1)); ok {
		t.Fatal("needs ≥3 observations")
	}
}
