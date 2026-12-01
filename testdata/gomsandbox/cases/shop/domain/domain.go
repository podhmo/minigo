package domain

import (
	"fmt"
	"strings"
)

type UnvalidatedOrderLine struct {
	ProductCode string
	Quantity    float64
}

type UnvalidatedOrder struct {
	OrderID       string
	CustomerEmail string
	Lines         []UnvalidatedOrderLine
}

type ProductCode struct {
	Kind string
	Code string
}

type OrderQuantity struct {
	Unit     int
	Kilogram float64
	IsUnit   bool
}

type ValidatedOrderLine struct {
	Product  ProductCode
	Quantity OrderQuantity
}

type ValidatedOrder struct {
	OrderID       string
	CustomerEmail string
	Lines         []ValidatedOrderLine
}

type PricedOrderLine struct {
	Product   ProductCode
	Quantity  OrderQuantity
	LinePrice float64
}

type PricedOrder struct {
	OrderID       string
	CustomerEmail string
	Lines         []PricedOrderLine
	Total         float64
}

type PlaceOrderError struct {
	Kind string
	Msg  string
}

func (e PlaceOrderError) Error() string { return e.Kind + ": " + e.Msg }

func validation(format string, args ...any) PlaceOrderError {
	return PlaceOrderError{Kind: "validation", Msg: fmt.Sprintf(format, args...)}
}

func toProductCode(s string) (ProductCode, error) {
	parts := strings.Split(s, "-")
	if len(parts) == 2 && parts[0] == "W" {
		return ProductCode{Kind: "Widget", Code: parts[1]}, nil
	}
	if len(parts) == 2 && parts[0] == "G" {
		return ProductCode{Kind: "Gizmo", Code: parts[1]}, nil
	}
	return ProductCode{}, validation("unknown product code: %s", s)
}

func toQuantity(p ProductCode, qty float64) (OrderQuantity, error) {
	if p.Kind == "Widget" {
		n := int(qty)
		if qty <= 0 {
			return OrderQuantity{}, validation("widget quantity must be positive")
		}
		if float64(n) != qty {
			return OrderQuantity{}, validation("widget quantity must be a whole number")
		}
		return OrderQuantity{Unit: n, IsUnit: true}, nil
	}
	if qty <= 0 {
		return OrderQuantity{}, validation("gizmo quantity must be positive")
	}
	return OrderQuantity{Kilogram: qty}, nil
}

func ValidateOrder(o UnvalidatedOrder) (ValidatedOrder, error) {
	if o.OrderID == "" {
		return ValidatedOrder{}, validation("order id is empty")
	}
	if !strings.Contains(o.CustomerEmail, "@") {
		return ValidatedOrder{}, validation("customer email has no @")
	}
	if len(o.Lines) == 0 {
		return ValidatedOrder{}, validation("order has no lines")
	}
	lines := make([]ValidatedOrderLine, 0, len(o.Lines))
	for _, line := range o.Lines {
		p, err := toProductCode(line.ProductCode)
		if err != nil {
			return ValidatedOrder{}, err
		}
		q, err := toQuantity(p, line.Quantity)
		if err != nil {
			return ValidatedOrder{}, err
		}
		lines = append(lines, ValidatedOrderLine{Product: p, Quantity: q})
	}
	return ValidatedOrder{OrderID: o.OrderID, CustomerEmail: o.CustomerEmail, Lines: lines}, nil
}

func unitPrice(p ProductCode) float64 {
	if p.Kind == "Widget" {
		return 10.5
	}
	return 3.25
}

func quantityValue(q OrderQuantity) float64 {
	if q.IsUnit {
		return float64(q.Unit)
	}
	return q.Kilogram
}

func PriceOrder(o ValidatedOrder) (PricedOrder, error) {
	lines := make([]PricedOrderLine, 0, len(o.Lines))
	total := 0.0
	for _, line := range o.Lines {
		price := unitPrice(line.Product) * quantityValue(line.Quantity)
		lines = append(lines, PricedOrderLine{Product: line.Product, Quantity: line.Quantity, LinePrice: price})
		total += price
	}
	if total > 10000 {
		return PricedOrder{}, PlaceOrderError{Kind: "pricing", Msg: "order total exceeds limit"}
	}
	return PricedOrder{OrderID: o.OrderID, CustomerEmail: o.CustomerEmail, Lines: lines, Total: total}, nil
}

func PlaceOrder(o UnvalidatedOrder) (PricedOrder, error) {
	validated, err := ValidateOrder(o)
	if err != nil {
		return PricedOrder{}, err
	}
	return PriceOrder(validated)
}
