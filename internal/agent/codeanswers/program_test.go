package codeanswers

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestWhatMayOrderAProgram(t *testing.T) {
	for _, m := range []string{
		"Направи ми малка програма за списък със задачи", "искам скрипт, който преименува снимките", "напиши ми бесеница на български", "трябва ми калкулатор за кредит",
		"можеш ли да ми направиш страничка за теглото", "Създай уеб страница за бюджета", "make me a small app for my weight", "направи ми програма, която пази тренировките ми във файл",
		"направи ми програма за магазина: добавям стока и прави таблица за Excel", "искам скрипт, който записва разходите в Excel", "write a script that saves my expenses for Excel",
	} {
		assert.True(t, ordersProgram(m), m)
	}
	for _, m := range []string{
		"какво е скрипт?", "програмата по телевизията беше скучна", "напиши ми скрипт на PowerShell", "write a script in Go that reverses a string", "направи ми програма за тренировки",
		"направи ми програма за екскурзията", "измисли програма за рождения ден на детето", "напиши ми писмо", "искам да програмирам", "направи макрос на VBA в едно приложение", "направи таблица",
		"направи ми калкулатор в Excel", "make me a calculator in Excel",
	} {
		assert.False(t, ordersProgram(m), m)
	}
}

func TestOnlyTheCode(t *testing.T) {
	for _, m := range []string{"само кода", "Дай ми само кода", "не, само кода тук", "искам само скрипта"} {
		assert.True(t, onlyTheCode.MatchString(m), m)
	}
	for _, m := range []string{"да", "само че кодът да е кратък", "добави код за отстъпка", "не само кода, а и обяснение как се пуска"} {
		assert.False(t, onlyTheCode.MatchString(m), m)
	}
}

func TestAnOrderHoldsWhatThePersonSaid(t *testing.T) {
	o := orderOf(" „Склад“ ", "Програма за магазин.", []string{"добавя стока;", "праща фактури", "  "}, []string{"програма за магазина, добавям стока"})
	assert.Equal(t, "Склад", o.Name)
	assert.Equal(t, "Програма за магазин", o.What)
	assert.Equal(t, []string{"добавя стока"}, o.Wants)

	o = orderOf("", "", []string{"следи теглото"}, []string{"make me an app that tracks my weight"})
	assert.Equal(t, "Програма", o.Name)
	assert.Equal(t, "Програма", o.What)
	assert.Equal(t, []string{"следи теглото"}, o.Wants, "a list in Bulgarian of an order in English")
}
