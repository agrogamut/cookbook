package bookdocx

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
)

type collectionModuleState struct {
	Code, Gap           string
	Present, Suppressed bool
	RetainForValidation bool
	Omissions           [32]byte
}

type collectionPurposeProof struct {
	Book                        int
	Language, Version, Template string
	Parts                       []ContentsPart
	Modules                     []collectionModuleState
}

func (doc ReaderDocument) collectionModuleStates() ([]collectionModuleState, error) {
	states := make([]collectionModuleState, len(recipeCollectionModules))
	for i, code := range recipeCollectionModules {
		states[i].Code = code
		for _, node := range doc.Nodes {
			module := node.Module
			if module == nil || module.Code != code {
				continue
			}
			if states[i].Present || !module.Content.DisplaySuppressed() {
				return nil, fmt.Errorf("collection omission has duplicate or visible module %s", code)
			}
			digest, err := module.Content.DisplayOmissionDigest(code)
			if err != nil {
				return nil, err
			}
			states[i] = collectionModuleState{Code: code, Gap: module.Content.Gap, Present: true,
				Suppressed: module.Content.Suppressed, RetainForValidation: module.Content.RetainForValidation, Omissions: digest}
		}
	}
	return states, nil
}

// Only ReadContent issues this proof, after the validated master suppression.
func (doc *ReaderDocument) bindCollectionPurpose() error {
	parts, err := MasterContents(doc.Book, doc.Language, doc.Version)
	if err != nil {
		return err
	}
	proof := &collectionPurposeProof{Book: doc.Book, Language: doc.Language, Version: doc.Version, Template: doc.TemplateSHA256}
	for _, part := range parts {
		prefix := fmt.Sprintf("master/book2/%s/v1/t1/", doc.Language)
		if part.RowSlot == prefix+"r2" || part.RowSlot == prefix+"r10" {
			proof.Parts = append(proof.Parts, part)
		}
	}
	if len(proof.Parts) != 2 || len(doc.RecipeReferences) != 0 {
		return fmt.Errorf("collection omission has inconsistent source or references")
	}
	proof.Modules, err = doc.collectionModuleStates()
	if err != nil {
		return err
	}
	doc.collectionPurpose = proof
	return nil
}

// The seal includes absence as well as the private source and module identity.
func (doc ReaderDocument) RecipeCollectionOmissionDigest() ([32]byte, error) {
	if proof := doc.collectionPurpose; proof != nil {
		if doc.Book != proof.Book || doc.Language != proof.Language || doc.Version != proof.Version || doc.TemplateSHA256 != proof.Template || len(doc.RecipeReferences) != 0 {
			return [32]byte{}, fmt.Errorf("collection omission document identity changed")
		}
		states, err := doc.collectionModuleStates()
		if err != nil {
			return [32]byte{}, err
		}
		if !slices.Equal(states, proof.Modules) {
			return [32]byte{}, fmt.Errorf("collection omission module presence or proof changed")
		}
	}
	data, err := json.Marshal(doc.collectionPurpose)
	if err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(data), nil
}

func (doc ReaderDocument) RecipeCollectionPurposeOmitted(part ContentsPart) (bool, error) {
	if doc.collectionPurpose == nil {
		return false, nil
	}
	if _, err := doc.RecipeCollectionOmissionDigest(); err != nil {
		return false, err
	}
	for _, source := range doc.collectionPurpose.Parts {
		if source.RowSlot == part.RowSlot {
			if source.HeadingSlot != part.HeadingSlot || source.Title != part.Title || source.Purpose != part.Purpose || !slices.Equal(source.Modules, part.Modules) {
				return false, fmt.Errorf("collection omission contents source changed at %s", part.RowSlot)
			}
			return true, nil
		}
	}
	return false, nil
}
