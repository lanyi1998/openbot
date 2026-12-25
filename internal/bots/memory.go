package bots

import (
	"sort"
	"strings"
	"unicode"

	"gorm.io/gorm"
	"project/internal/models"
)

const recallLimit = 12

func queryTerms(query string) []string {
	fields := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
	seen := map[string]bool{}
	var terms []string
	add := func(term string) {
		if len(terms) < 20 && !seen[term] {
			terms = append(terms, term)
			seen[term] = true
		}
	}
	for _, word := range fields {
		runes := []rune(word)
		if len(runes) < 2 {
			continue
		}
		hasHan := false
		for _, r := range runes {
			if unicode.Is(unicode.Han, r) {
				hasHan = true
				break
			}
		}
		if hasHan {
			// Chinese terms frequently appear without spaces.
			for i := 0; i+1 < len(runes) && len(terms) < 20; i++ {
				if unicode.Is(unicode.Han, runes[i]) && unicode.Is(unicode.Han, runes[i+1]) {
					add(string(runes[i : i+2]))
				}
			}
		} else {
			add(word)
		}
	}
	return terms
}

func (s Store) recall(user uint64, botID, query string) ([]models.BotMemory, error) {
	scope := s.DB.Where("user_id = ? AND bot_id = ?", user, botID)
	terms := queryTerms(query)
	var matches []models.BotMemory
	if len(terms) > 0 {
		var predicates []string
		var args []any
		for _, term := range terms {
			predicates = append(predicates, "(LOWER(topic) LIKE ? OR LOWER(content) LIKE ?)")
			args = append(args, "%"+term+"%", "%"+term+"%")
		}
		if err := scope.Session(&gorm.Session{}).Where("("+strings.Join(predicates, " OR ")+")", args...).Order("updated_at DESC").Limit(80).Find(&matches).Error; err != nil {
			return nil, err
		}
		score := func(memory models.BotMemory) int {
			topic, content := strings.ToLower(memory.Topic), strings.ToLower(memory.Content)
			total := 0
			for _, term := range terms {
				if strings.Contains(topic, term) {
					total += 3
				}
				if strings.Contains(content, term) {
					total++
				}
			}
			return total
		}
		sort.SliceStable(matches, func(i, j int) bool { return score(matches[i]) > score(matches[j]) })
	}
	var recent []models.BotMemory
	if err := scope.Order("updated_at DESC").Limit(recallLimit).Find(&recent).Error; err != nil {
		return nil, err
	}
	result := make([]models.BotMemory, 0, recallLimit)
	seen := map[string]bool{}
	for _, group := range [][]models.BotMemory{matches, recent} {
		for _, memory := range group {
			if seen[memory.ID] {
				continue
			}
			result = append(result, memory)
			seen[memory.ID] = true
			if len(result) == recallLimit {
				return result, nil
			}
		}
	}
	return result, nil
}
