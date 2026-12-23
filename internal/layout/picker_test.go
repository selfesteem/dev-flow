package layout

import (
	"fmt"
	"strings"
	"testing"
)

func TestPickerBounds(t *testing.T) {
	p := NewPicker("t", []string{"a", "b", "c"})
	p.Up()
	if p.Index() != 0 {
		t.Fatalf("Up 후 index = %d, want 0", p.Index())
	}
	for i := 0; i < 5; i++ {
		p.Down()
	}
	if p.Index() != 2 {
		t.Fatalf("Down 5회 후 index = %d, want 2", p.Index())
	}
}

func TestPickerViewMarksSelected(t *testing.T) {
	p := NewPicker("t", []string{"first", "second", "third"})
	p.Down()
	for _, line := range strings.Split(p.View(60), "\n") {
		if strings.Contains(line, "▶") {
			if !strings.Contains(line, "second") {
				t.Fatalf("▶ 줄에 second 없음: %q", line)
			}
			return
		}
	}
	t.Fatal("▶ 줄이 없음")
}

func TestPickerViewScrollsWindow(t *testing.T) {
	items := make([]string, 15)
	for i := range items {
		items[i] = fmt.Sprintf("item-%02d", i)
	}
	p := NewPicker("t", items)
	for i := 0; i < 12; i++ {
		p.Down()
	}
	v := p.View(60)
	if !strings.Contains(v, "item-12") {
		t.Error("12번째 항목이 보이지 않음")
	}
	if strings.Contains(v, "item-00") {
		t.Error("0번째 항목이 보이면 안 됨")
	}
}

func TestLayoutSetPickerRendersInPlaceOfInput(t *testing.T) {
	l := NewLayout()
	l.SetSize(80, 30)
	if l.PickerActive() {
		t.Fatal("초기에는 picker가 비활성이어야 한다")
	}
	l.SetPicker(NewPicker("선택", []string{"alpha", "beta"}))
	if !l.PickerActive() {
		t.Fatal("PickerActive = false")
	}
	if v := l.View(); !strings.Contains(v, "alpha") || !strings.Contains(v, "▶") {
		t.Error("View에 picker가 렌더링되지 않음")
	}
	l.SetPicker(nil)
	if l.PickerActive() {
		t.Fatal("해제 후에도 활성")
	}
}

func TestPickerSkipsSeparator(t *testing.T) {
	p := NewPicker("t", []string{"a", "──", "b"})
	p.SetSeparator(1)
	p.Down()
	if p.Index() != 2 {
		t.Fatalf("Down 후 index = %d, want 2", p.Index())
	}
	p.Up()
	if p.Index() != 0 {
		t.Fatalf("Up 후 index = %d, want 0", p.Index())
	}
	q := NewPicker("t", []string{"──", "b"})
	q.SetSeparator(0)
	if q.Index() != 1 {
		t.Fatalf("첫 항목이 구분선이면 index = %d, want 1", q.Index())
	}
	q.Up()
	if q.Index() != 1 {
		t.Fatalf("Up 후 index = %d, want 1", q.Index())
	}
}
