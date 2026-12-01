package main

import (
	"fmt"

	"github.com/podhmo/minigo/testdata/gomsandbox/cases/shop/domain"
)

func showLine(line domain.PricedOrderLine) string {
	product := line.Product.Kind + "(" + line.Product.Code + ")"
	qty := fmt.Sprintf("%.1f kg", line.Quantity.Kilogram)
	if line.Quantity.IsUnit {
		qty = fmt.Sprintf("%d units", line.Quantity.Unit)
	}
	return fmt.Sprintf("%s %s -> %.2f", product, qty, line.LinePrice)
}

func runOrder(order domain.UnvalidatedOrder) {
	placed, err := domain.PlaceOrder(order)
	if err != nil {
		fmt.Printf("order %s REJECTED: %s\n", order.OrderID, err)
		return
	}
	fmt.Printf("order %s (total %.2f)\n", placed.OrderID, placed.Total)
	for _, line := range placed.Lines {
		fmt.Println("  " + showLine(line))
	}
}

func main() {
	runOrder(domain.UnvalidatedOrder{OrderID: "O-100", CustomerEmail: "taro@example.com", Lines: []domain.UnvalidatedOrderLine{{ProductCode: "W-1234", Quantity: 3}, {ProductCode: "G-777", Quantity: 0.5}}})
	runOrder(domain.UnvalidatedOrder{OrderID: "O-101", CustomerEmail: "hanako@example.com", Lines: []domain.UnvalidatedOrderLine{{ProductCode: "W-1234", Quantity: 1.5}}})
	runOrder(domain.UnvalidatedOrder{OrderID: "O-102", CustomerEmail: "jiro@example.com", Lines: []domain.UnvalidatedOrderLine{{ProductCode: "X-999", Quantity: 1}}})
	runOrder(domain.UnvalidatedOrder{OrderID: "O-103", CustomerEmail: "not-an-email", Lines: []domain.UnvalidatedOrderLine{{ProductCode: "G-1", Quantity: 1}}})
}
