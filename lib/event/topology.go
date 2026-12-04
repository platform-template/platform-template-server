package event

import "github.com/distributed-programming-2026/go-sdk/pkg/amqp"

func DeclareSubscriber(connection amqp.Connection, queueName string, routingKeys ...string) {
	queue := &amqp.QueueConfig{
		Name:    queueName,
		Durable: true,
		DLQ: &amqp.DLQConfig{
			Exchange:   *DomainDeadLetterExchange(),
			Queue:      queueName + ".dead",
			RoutingKey: queueName,
			Durable:    true,
		},
	}
	binding := &amqp.BindConfig{QueueName: queueName, ExchangeName: DomainExchange().Name, RoutingKeys: routingKeys}
	connection.Producer(DomainExchange(), queue, binding)
}
